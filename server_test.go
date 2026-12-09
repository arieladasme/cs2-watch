package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeRegistry builds a registry without touching the network: the real
// NewRegistry starts RCON, A2S and status loops per server.
func fakeRegistry(t *testing.T, cfgs ...ServerConfig) *Registry {
	t.Helper()
	r := &Registry{servers: map[string]*Server{}, cfg: &Config{AuthToken: "tok"}}
	for _, sc := range cfgs {
		sc.fill()
		r.servers[sc.ID] = &Server{cfg: sc, hub: NewHub(10), stats: &Stats{}, stop: func() {}}
		r.order = append(r.order, sc.ID)
		r.cfg.Servers = append(r.cfg.Servers, sc)
	}
	return r
}

// The server list is the only endpoint the browser always has open, so it must
// never carry the RCON password or the database DSN.
func TestServersResponseHidesSecrets(t *testing.T) {
	reg := fakeRegistry(t, ServerConfig{
		ID: "gks", Name: "GKS", GameServer: "1.2.3.4:27015",
		RconPassword: "super-secret-rcon", MySQLDSN: "user:hunter2@tcp(db:3306)/gg",
		Kind: KindGunGame,
	})
	mux := http.NewServeMux()
	registerAPI(mux, &Config{AuthToken: "tok"}, reg)

	req := httptest.NewRequest("GET", "/api/servers", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
	for _, secret := range []string{"super-secret-rcon", "hunter2", "rcon_password", "mysql_dsn"} {
		if strings.Contains(body, secret) {
			t.Errorf("server list leaks %q: %s", secret, body)
		}
	}
	var rows []ServerRow
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].HasRcon || !rows[0].HasStats || rows[0].Kind != KindGunGame {
		t.Errorf("row lost the flags the UI needs: %+v", rows)
	}
}

func TestUnknownServerIs404(t *testing.T) {
	reg := fakeRegistry(t, ServerConfig{ID: "a", GameServer: "h:1", RconPassword: "p"})
	mux := http.NewServeMux()
	registerAPI(mux, &Config{AuthToken: "tok"}, reg)
	for _, path := range []string{"/api/s/nope/state", "/api/s/nope/bans", "/events?server=nope"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, rec.Code)
		}
	}
}

func TestAuthIsRequired(t *testing.T) {
	reg := fakeRegistry(t, ServerConfig{ID: "a", GameServer: "h:1", RconPassword: "p"})
	mux := http.NewServeMux()
	registerAPI(mux, &Config{AuthToken: "tok"}, reg)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/servers", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d, want 401", rec.Code)
	}
}

// An authenticated client must not choose where the ban list is written.
func TestUpsertIgnoresClientBansFile(t *testing.T) {
	reg := fakeRegistry(t, ServerConfig{ID: "a", GameServer: "127.0.0.1:1", RconPassword: "p", BansFile: "keep.json"})
	t.Cleanup(func() {
		for _, s := range reg.List() {
			s.stop()
		}
	})
	for id, want := range map[string]string{"a": "keep.json", "b": "bans-b.json"} {
		sc := ServerConfig{ID: id, GameServer: "127.0.0.1:1", RconPassword: "p", BansFile: "../../evil.json"}
		if err := reg.Upsert(sc); err != nil {
			t.Fatal(err)
		}
		if s, _ := reg.Get(id); s.cfg.BansFile != want {
			t.Errorf("%s: bans_file = %q, want %q", id, s.cfg.BansFile, want)
		}
	}
}

// Removing a server has to stop its loops, or they keep polling an address the
// user already deleted.
func TestRemoveStopsTheServer(t *testing.T) {
	reg := fakeRegistry(t, ServerConfig{ID: "a", GameServer: "h:1", RconPassword: "p"},
		ServerConfig{ID: "b", GameServer: "h:2", RconPassword: "p"})
	ctx, cancel := context.WithCancel(context.Background())
	reg.servers["a"].stop = cancel

	if err := reg.Remove("a"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	default:
		t.Error("Remove did not cancel the server's context")
	}
	if got := reg.IDs(); len(got) != 1 || got[0] != "b" {
		t.Errorf("ids after remove = %v", got)
	}
	if err := reg.Remove("a"); err == nil {
		t.Error("removing twice should fail")
	}
	if got := sortedIDs(reg); len(got) != 1 {
		t.Errorf("sortedIDs = %v", got)
	}
}

func TestFixMojibake(t *testing.T) {
	// What go-a2s hands back for "🔪 || GKS ||", byte by byte.
	mangled := "ðŸ”ª || GKS ||"
	if got, want := fixMojibake(mangled), "\U0001f52a || GKS ||"; got != want {
		t.Errorf("fixMojibake = %q, want %q", got, want)
	}
	for _, plain := range []string{"plain ascii", "café already fine", "🔪 ok"} {
		if got := fixMojibake(plain); got != plain {
			t.Errorf("fixMojibake(%q) = %q, should be left alone", plain, got)
		}
	}
}
