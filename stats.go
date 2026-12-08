package main

import (
	"context"
	"database/sql"
	"html"
	"net/http"
	"strconv"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// Stats reads the game's MySQL database: the match log GGExtras writes plus GG2's own
// player table. Read-only and optional — without a DSN the tab just says so.
type Stats struct{ db *sql.DB }

func NewStats(dsn string) *Stats {
	if dsn == "" {
		return &Stats{}
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return &Stats{}
	}
	db.SetMaxOpenConns(4)
	db.SetConnMaxLifetime(5 * time.Minute)
	return &Stats{db: db}
}

type MapRow struct {
	Map     string `json:"map"`
	Matches int    `json:"matches"`
	AvgSecs int    `json:"avg_seconds"`
	Humans  int    `json:"max_humans"`
	Last    string `json:"last"`
}

type WinnerRow struct {
	Name string `json:"name"`
	Wins int    `json:"wins"`
}

type MatchRow struct {
	Map    string `json:"map"`
	Winner string `json:"winner"`
	Secs   int    `json:"seconds"`
	Humans int    `json:"humans"`
	Bots   int    `json:"bots"`
	Ended  string `json:"ended"`
}

func (s *Stats) query(ctx context.Context, q string, scan func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Snapshot runs the three dashboard queries. Any of them failing fails the whole call:
// a half-empty stats tab would look like "nobody played" instead of "the database is down".
func (s *Stats) Snapshot(ctx context.Context) (map[string]any, error) {
	maps := []MapRow{}
	err := s.query(ctx, `SELECT map, COUNT(*), ROUND(AVG(duration_s)), MAX(humans),
		DATE_FORMAT(MAX(ended_at), '%Y-%m-%d %H:%i')
		FROM ggextras_matches GROUP BY map ORDER BY COUNT(*) DESC, map`,
		func(r *sql.Rows) error {
			var m MapRow
			if err := r.Scan(&m.Map, &m.Matches, &m.AvgSecs, &m.Humans, &m.Last); err != nil {
				return err
			}
			maps = append(maps, m)
			return nil
		})
	if err != nil {
		return nil, err
	}

	top := []WinnerRow{}
	err = s.query(ctx, `SELECT name, wins FROM gungame_playerdata
		WHERE wins > 0 ORDER BY wins DESC, name LIMIT 15`,
		func(r *sql.Rows) error {
			var w WinnerRow
			if err := r.Scan(&w.Name, &w.Wins); err != nil {
				return err
			}
			w.Name = html.UnescapeString(w.Name) // GG2 stores names HTML-escaped
			top = append(top, w)
			return nil
		})
	if err != nil {
		return nil, err
	}

	recent := []MatchRow{}
	err = s.query(ctx, `SELECT map, winner_name, duration_s, humans, bots,
		DATE_FORMAT(ended_at, '%Y-%m-%d %H:%i') FROM ggextras_matches
		ORDER BY ended_at DESC LIMIT 20`,
		func(r *sql.Rows) error {
			var m MatchRow
			if err := r.Scan(&m.Map, &m.Winner, &m.Secs, &m.Humans, &m.Bots, &m.Ended); err != nil {
				return err
			}
			m.Winner = html.UnescapeString(m.Winner)
			recent = append(recent, m)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return map[string]any{"maps": maps, "top": top, "recent": recent}, nil
}

// RecentMaps lists the maps most recently finished on, newest first, one entry per map.
func (s *Stats) RecentMaps(ctx context.Context, n int) []string {
	if s.db == nil {
		return nil
	}
	out := []string{}
	err := s.query(ctx, `SELECT map FROM ggextras_matches GROUP BY map ORDER BY MAX(ended_at) DESC LIMIT `+strconv.Itoa(n),
		func(r *sql.Rows) error {
			var m string
			if err := r.Scan(&m); err != nil {
				return err
			}
			out = append(out, m)
			return nil
		})
	if err != nil {
		return nil
	}
	return out
}

func registerStats(mux *http.ServeMux, cfg *Config, reg *Registry) {
	mux.HandleFunc("GET /api/s/{id}/stats", perServer(cfg, reg, func(w http.ResponseWriter, r *http.Request, srv *Server) {
		stats := srv.stats
		if stats.db == nil {
			writeJSON(w, map[string]any{"ok": false, "error": "no mysql_dsn in the config"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		snap, err := stats.Snapshot(ctx)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		snap["ok"] = true
		writeJSON(w, snap)
	}))
}
