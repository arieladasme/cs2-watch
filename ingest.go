package main

import (
	"bufio"
	"log"
	"net"
	"net/http"
	"strings"
)

// registerIngest wires POST /ingest, the endpoint the game server is pointed
// at via logaddress_add_http. The game server can't send auth, so the check is
// remote IP == configured game server host (or loopback for same-machine setups).
func registerIngest(mux *http.ServeMux, cfg *Config, reg *Registry) {
	mux.HandleFunc("POST /ingest/{id}", func(w http.ResponseWriter, r *http.Request) {
		srv, ok := reg.Get(r.PathValue("id"))
		if !ok {
			http.Error(w, "unknown server", http.StatusNotFound)
			return
		}
		hub := srv.hub
		gameHost, _, _ := net.SplitHostPort(srv.cfg.GameServer)
		remote, _, _ := net.SplitHostPort(r.RemoteAddr)
		if remote != gameHost {
			ip := net.ParseIP(remote)
			if ip == nil || !ip.IsLoopback() {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}

		// Headers carry a free state snapshot per POST (validated 2026-07-17,
		// see testdata/log-samples.txt): map, game state, team scores, instance token.
		restarted := hub.SetGameState(
			r.Header.Get("X-Game-Map"),
			r.Header.Get("X-Game-State"),
			r.Header.Get("X-Game-ScoreCT"),
			r.Header.Get("X-Game-ScoreT"),
			r.Header.Get("X-Server-Instance-Token"),
		)
		if restarted {
			log.Printf("game server instance changed (restart detected)")
		}

		var lines []string
		sc := bufio.NewScanner(r.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" || isPanelEcho(line, srv.cfg.MapsCommand) {
				continue // our own bookkeeping commands, they drown the log view
			}
			lines = append(lines, line)
		}
		hub.ApplyLogLines(lines)
		hub.AddLines(lines)

		// 200 acks this X-LogBytes range; the server then advances its buffer.
		w.WriteHeader(http.StatusOK)
	})
}

// isPanelEcho reports whether a line is the server echoing back a command the panel
// issues by itself (status poll, log registration, map list). Commands the operator
// types still show up: those are worth seeing next to what happened after them.
func isPanelEcho(line string, mapsCommand string) bool {
	i := strings.Index(line, `: command "`)
	if i < 0 {
		return false
	}
	cmd := strings.TrimSuffix(line[i+len(`: command "`):], `"`)
	if mapsCommand != "" && cmd == mapsCommand {
		return true
	}
	return cmd == "status" || cmd == "log on" || cmd == "nextlevel" || cmd == "echo cs2-watch" ||
		strings.HasPrefix(cmd, "logaddress_add_http") || strings.HasPrefix(cmd, "logaddress_del_http")
}
