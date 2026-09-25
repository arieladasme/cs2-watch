package main

import (
	"context"
	"log"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	a2s "github.com/rumblefrog/go-a2s"
)

// a2sLoop polls the game server every 3s for the player list and the server
// summary shown in the server list. A2S is a plain Valve UDP query — it needs
// no plugin and no RCON password, so a misconfigured server still reports.
func a2sLoop(ctx context.Context, s *Server) {
	var last []Player
	errLogged := false
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		players, sum, err := queryServer(s.cfg.GameServer)
		if err != nil {
			if !errLogged { // log once per outage, not every 3s
				log.Printf("[%s] a2s: %v (retrying quietly)", s.cfg.ID, err)
				errLogged = true
			}
			s.setSummary(A2SSummary{CheckedAt: time.Now()})
		} else {
			errLogged = false
			s.setSummary(sum)
			if !reflect.DeepEqual(players, last) {
				last = players
				s.hub.SetPlayers(players)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// cp1252High maps the bytes 0x80-0x9F back from the characters Windows-1252
// shows for them; U+FFFD marks the five that have no character.
const cp1252High = "€�‚ƒ„…†‡ˆ‰Š‹Œ�Ž��‘’“”•–—˜™š›œ�žŸ"

// fixMojibake undoes the classic "UTF-8 decoded as Windows-1252" mangling: go-a2s
// hands back the hostname byte by byte, so a knife emoji in a server name arrives
// as four accented characters instead.
func fixMojibake(s string) string {
	raw := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r <= 0xFF:
			raw = append(raw, byte(r))
		default:
			i := strings.IndexRune(cp1252High, r)
			if i < 0 {
				return s // a character no byte maps to: the text is already fine
			}
			raw = append(raw, byte(0x80+utf8.RuneCountInString(cp1252High[:i])))
		}
	}
	fixed := string(raw)
	if !utf8.ValidString(fixed) || fixed == s {
		return s
	}
	return fixed
}

// queryServer returns the player list plus the summary (hostname, map, counts)
// and the round-trip time of the info query, which is the ping the list shows.
func queryServer(addr string) ([]Player, A2SSummary, error) {
	client, err := a2s.NewClient(addr)
	if err != nil {
		return nil, A2SSummary{}, err
	}
	defer client.Close()

	started := time.Now()
	info, err := client.QueryInfo()
	if err != nil {
		return nil, A2SSummary{}, err
	}
	sum := A2SSummary{
		Online:     true,
		Hostname:   fixMojibake(info.Name),
		Map:        info.Map,
		Players:    int(info.Players),
		MaxPlayers: int(info.MaxPlayers),
		Bots:       int(info.Bots),
		PingMS:     int(time.Since(started).Milliseconds()),
		CheckedAt:  time.Now(),
	}

	pi, err := client.QueryPlayer()
	if err != nil {
		return nil, sum, nil // the summary is still good; the roster comes from the log anyway
	}
	players := make([]Player, 0, len(pi.Players))
	for _, p := range pi.Players {
		players = append(players, Player{Name: p.Name, Score: int(p.Score), Duration: p.Duration})
	}
	return players, sum, nil
}
