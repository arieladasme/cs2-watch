package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// authed wraps a handler with static-token auth.
// Accepts Authorization: Bearer <token> or ?token= (EventSource can't set headers).
func authed(cfg *Config, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("token")
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tok = strings.TrimPrefix(h, "Bearer ")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(cfg.AuthToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

type MapEntry struct {
	Name       string `json:"name"`
	WorkshopID string `json:"workshop_id,omitempty"`
	State      string `json:"state,omitempty"` // "off" = out of the pool, "pending" = leaves it at the next map
}

// isMapName keeps separator lines and console noise ("---------players--------",
// "#end") out of the picker: a CS2 map name is only letters, digits and underscores.
func isMapName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// parseMapList reads "name [workshop id] [off|pending]" lines. Anything else (an "Unknown
// command" reply, an error message) is skipped rather than shown as a map.
func parseMapList(out string) []MapEntry {
	maps := []MapEntry{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || len(f) > 3 || !isMapName(f[0]) {
			continue
		}
		m := MapEntry{Name: f[0]}
		ok := true
		for _, v := range f[1:] {
			switch {
			case v == "off" || v == "pending":
				m.State = v
			case m.WorkshopID == "" && strings.Trim(v, "0123456789") == "":
				m.WorkshopID = v
			default:
				ok = false
			}
		}
		if ok {
			maps = append(maps, m)
		}
	}
	return maps
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// perServer adapts a handler that needs the server named in the {id} path value.
func perServer(cfg *Config, reg *Registry, h func(http.ResponseWriter, *http.Request, *Server)) http.HandlerFunc {
	return authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		s, ok := serverFrom(reg, w, r)
		if !ok {
			return
		}
		h(w, r, s)
	})
}

func registerAPI(mux *http.ServeMux, cfg *Config, reg *Registry) {
	mux.HandleFunc("GET /api/servers", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		rows := []ServerRow{}
		for _, s := range reg.List() {
			rows = append(rows, s.Row())
		}
		writeJSON(w, rows)
	}))

	// Add or edit a server. Secrets left empty on an edit keep their stored value,
	// so the panel never has to send the password back to the browser to edit a name.
	mux.HandleFunc("POST /api/servers", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		var req ServerConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		req.ID = strings.TrimSpace(req.ID)
		req.GameServer = strings.TrimSpace(req.GameServer)
		if !ValidID(req.ID) {
			writeJSON(w, map[string]any{"ok": false, "error": "id: a-z, 0-9, - and _ only"})
			return
		}
		if !strings.Contains(req.GameServer, ":") {
			writeJSON(w, map[string]any{"ok": false, "error": "game_server must be host:port"})
			return
		}
		if old, exists := reg.Get(req.ID); exists {
			if req.RconPassword == "" {
				req.RconPassword = old.cfg.RconPassword
			}
			if req.MySQLDSN == "" {
				req.MySQLDSN = old.cfg.MySQLDSN
			}
			if len(req.QuickCommands) == 0 {
				req.QuickCommands = old.cfg.QuickCommands
			}
		}
		if req.RconPassword == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "rcon_password required"})
			return
		}
		// Check the credentials before storing them: a server that can't be reached
		// is worth rejecting now rather than looking broken in the list later.
		probe := NewRconClient(req.GameServer, req.RconPassword)
		if _, err := probe.Exec("echo cs2-watch"); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": rconHint(err, req.GameServer)})
			return
		}
		if err := reg.Upsert(req); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/settings", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ingest_base_url": reg.IngestBase()})
	}))

	mux.HandleFunc("POST /api/settings", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IngestBaseURL string `json:"ingest_base_url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		base := strings.TrimSuffix(strings.TrimSpace(req.IngestBaseURL), "/")
		if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
			writeJSON(w, map[string]any{"ok": false, "error": "must start with http:// or https://"})
			return
		}
		if err := reg.SetIngestBase(base); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))

	mux.HandleFunc("DELETE /api/servers/{id}", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		if err := reg.Remove(r.PathValue("id")); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /api/s/{id}/rcon", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		var req struct {
			Command string `json:"command"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
			http.Error(w, `bad request: expected {"command": "..."}`, http.StatusBadRequest)
			return
		}
		out, err := s.rc.Exec(req.Command)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "output": out})
	}))

	mux.HandleFunc("GET /api/s/{id}/state", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		writeJSON(w, s.hub.StateSnapshot())
	}))

	mux.HandleFunc("GET /api/s/{id}/meta", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		maps := make([]MapEntry, 0, len(s.cfg.Maps))
		for _, m := range s.cfg.Maps {
			maps = append(maps, MapEntry{Name: m})
		}
		if s.cfg.MapsCommand != "" { // asked live on every call, so the picker follows the server's pool
			if out, err := s.rc.Exec(s.cfg.MapsCommand); err == nil {
				maps = parseMapList(out)
			}
		}
		next := ""
		if out, err := s.rc.Exec("nextlevel"); err == nil { // "nextlevel = aim_deagle"
			if _, v, ok := strings.Cut(out, "="); ok {
				next = strings.TrimSpace(v)
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		writeJSON(w, map[string]any{
			"id": s.cfg.ID, "kind": s.cfg.Kind, "server": s.cfg.GameServer,
			"quick_commands": s.cfg.QuickCommands, "maps": maps,
			"next_map": next, "recent_maps": s.stats.RecentMaps(ctx, 3),
		})
	}))

	mux.HandleFunc("GET /api/s/{id}/bans", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		writeJSON(w, s.bans.List())
	}))

	mux.HandleFunc("POST /api/s/{id}/bans", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		var req struct {
			SteamID string `json:"steamid"`
			Name    string `json:"name"`
			Reason  string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		req.SteamID = strings.TrimSpace(req.SteamID)
		if req.SteamID == "" || req.SteamID == "BOT" {
			http.Error(w, "steamid required (bots can't be banned)", http.StatusBadRequest)
			return
		}
		entry := BanEntry{SteamID: req.SteamID, Name: req.Name, Reason: req.Reason, CreatedAt: time.Now()}
		if p, ok := s.hub.FindBySteamID(req.SteamID); ok { // online: capture identity and kick now
			if entry.Name == "" {
				entry.Name = p.Name
			}
			entry.IP = p.Addr
			go s.rc.Exec(fmt.Sprintf("kickid %d", p.UserID))
		}
		s.bans.Add(entry)
		writeJSON(w, map[string]any{"ok": true})
	}))

	mux.HandleFunc("POST /api/s/{id}/unban", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, s *Server) {
		var req struct {
			SteamID string `json:"steamid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"ok": s.bans.Remove(strings.TrimSpace(req.SteamID))})
	}))

	// EventSource can't send headers, so the server comes in the query string too.
	mux.HandleFunc("GET /events", authed(cfg, func(w http.ResponseWriter, r *http.Request) {
		s, ok := reg.Get(r.URL.Query().Get("server"))
		if !ok {
			http.Error(w, "unknown server", http.StatusNotFound)
			return
		}
		s.hub.ServeSSE(w, r)
	}))
}

// rconHint turns a raw network error into something a person can act on.
func rconHint(err error, addr string) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "authentication failed"):
		return "wrong RCON password"
	case strings.Contains(msg, "refused"), strings.Contains(msg, "timeout"),
		strings.Contains(msg, "no such host"), strings.Contains(msg, "unreachable"):
		return "cannot reach " + addr + ": check the IP and port, and that the server is running"
	}
	return "rcon: " + msg
}
