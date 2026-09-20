package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// Source RCON packet types.
const (
	rconExec     = 2
	rconAuth     = 3
	rconAuthResp = 2

	// CS2 answers plugin commands a frame or more later and splits long replies, so
	// each Exec keeps reading until the server goes quiet for this long.
	rconDrain = 300 * time.Millisecond
)

// RconClient is a lazy, auto-reconnecting wrapper around a single RCON connection.
type RconClient struct {
	addr     string
	password string

	mu   sync.Mutex
	conn net.Conn
	seq  int32
}

func NewRconClient(addr, password string) *RconClient {
	return &RconClient{addr: addr, password: password}
}

func writePacket(w net.Conn, id, kind int32, body string) error {
	payload := make([]byte, 0, len(body)+10)
	payload = binary.LittleEndian.AppendUint32(payload, uint32(id))
	payload = binary.LittleEndian.AppendUint32(payload, uint32(kind))
	payload = append(payload, body...)
	payload = append(payload, 0, 0)
	frame := binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))
	_, err := w.Write(append(frame, payload...))
	return err
}

func readPacket(r net.Conn) (id, kind int32, body string, err error) {
	var size uint32
	if err = binary.Read(r, binary.LittleEndian, &size); err != nil {
		return
	}
	if size < 10 || size > 4*1024*1024 {
		return 0, 0, "", fmt.Errorf("rcon: bogus packet size %d", size)
	}
	buf := make([]byte, size)
	if _, err = io.ReadFull(r, buf); err != nil {
		return
	}
	id = int32(binary.LittleEndian.Uint32(buf[0:4]))
	kind = int32(binary.LittleEndian.Uint32(buf[4:8]))
	return id, kind, string(buf[8 : size-2]), nil
}

func (c *RconClient) connectLocked() error {
	conn, err := net.DialTimeout("tcp", c.addr, 10*time.Second)
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := writePacket(conn, 1, rconAuth, c.password); err != nil {
		conn.Close()
		return err
	}
	for {
		id, kind, _, err := readPacket(conn)
		if err != nil {
			conn.Close()
			return err
		}
		if kind != rconAuthResp {
			continue // CS2 sends an empty RESP_VALUE before the auth answer
		}
		if id == -1 {
			conn.Close()
			return errors.New("rcon: authentication failed")
		}
		break
	}
	c.conn = conn
	return nil
}

func (c *RconClient) execLocked(cmd string) (string, error) {
	c.seq++
	id := c.seq
	c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := writePacket(c.conn, id, rconExec, cmd); err != nil {
		return "", err
	}
	var sb strings.Builder
	for { // a late reply from an earlier command carries its own id: skip it
		rid, _, body, err := readPacket(c.conn)
		if err != nil {
			return "", err
		}
		if rid == id {
			sb.WriteString(body)
			break
		}
	}
	for { // long replies arrive split across packets
		c.conn.SetReadDeadline(time.Now().Add(rconDrain))
		rid, _, more, err := readPacket(c.conn)
		if err != nil {
			break
		}
		if rid == id {
			sb.WriteString(more)
		}
	}
	return sb.String(), nil
}

// Exec runs a command, reconnecting once if the connection went stale
// (game server restart, idle timeout).
func (c *RconClient) Exec(cmd string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		if err := c.connectLocked(); err != nil {
			return "", err
		}
	}
	out, err := c.execLocked(cmd)
	if err == nil {
		return out, nil
	}
	c.conn.Close()
	c.conn = nil
	if err := c.connectLocked(); err != nil {
		return "", err
	}
	return c.execLocked(cmd)
}
