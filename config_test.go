package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A config written before multi-server support has to keep working untouched:
// people are running the panel with it right now.
func TestLoadConfigMigratesLegacy(t *testing.T) {
	path := writeTemp(t, `{
		"game_server": "1.2.3.4:27015",
		"rcon_password": "secret",
		"auth_token": "tok",
		"ingest_url": "https://tunnel.example.com/ingest",
		"maps_command": "ggx_maps",
		"mysql_dsn": "u:p@tcp(h:3306)/db",
		"quick_commands": [{"label": "End warmup", "command": "mp_warmup_end"}]
	}`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Servers) != 1 {
		t.Fatalf("expected the old server to be migrated, got %d", len(cfg.Servers))
	}
	s := cfg.Servers[0]
	if s.ID != "default" || s.GameServer != "1.2.3.4:27015" || s.RconPassword != "secret" {
		t.Errorf("migrated server lost data: %+v", s)
	}
	if s.Kind != KindGunGame {
		t.Errorf("an existing panel is a gungame one, got kind %q", s.Kind)
	}
	if s.BansFile != "bans-default.json" {
		t.Errorf("bans file default = %q", s.BansFile)
	}
	if got, want := cfg.IngestBaseURL, "https://tunnel.example.com"; got != want {
		t.Errorf("ingest base = %q, want %q", got, want)
	}
	if got, want := cfg.IngestURL("default"), "https://tunnel.example.com/ingest/default"; got != want {
		t.Errorf("ingest url = %q, want %q", got, want)
	}
	if cfg.Listen != "127.0.0.1:8080" {
		t.Errorf("listen default = %q", cfg.Listen)
	}
}

func TestLoadConfigMultipleServers(t *testing.T) {
	path := writeTemp(t, `{
		"auth_token": "tok",
		"servers": [
			{"id": "gks", "game_server": "1.1.1.1:27015", "rcon_password": "a", "kind": "gungame"},
			{"id": "casual", "game_server": "2.2.2.2:27015", "rcon_password": "b"}
		]
	}`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Servers) != 2 || cfg.Servers[0].ID != "gks" || cfg.Servers[1].ID != "casual" {
		t.Fatalf("config order not preserved: %+v", cfg.Servers)
	}
	if !cfg.Servers[0].IsGunGame() || cfg.Servers[1].IsGunGame() {
		t.Errorf("kind not applied: %+v", cfg.Servers)
	}
	if len(cfg.Servers[1].QuickCommands) == 0 {
		t.Error("a server without buttons should get the defaults")
	}
}

func TestLoadConfigRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"no auth token": `{"servers":[{"id":"a","game_server":"h:1","rcon_password":"p"}]}`,
		"bad id":        `{"auth_token":"t","servers":[{"id":"Bad Id","game_server":"h:1","rcon_password":"p"}]}`,
		"duplicated id": `{"auth_token":"t","servers":[{"id":"a","game_server":"h:1","rcon_password":"p"},{"id":"a","game_server":"h:2","rcon_password":"p"}]}`,
		"no rcon":       `{"auth_token":"t","servers":[{"id":"a","game_server":"h:1"}]}`,
	}
	for name, body := range cases {
		if _, err := LoadConfig(writeTemp(t, body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestConfigSaveRoundTrip(t *testing.T) {
	path := writeTemp(t, `{"auth_token":"tok","servers":[{"id":"a","game_server":"h:1","rcon_password":"p"}]}`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Servers = append(cfg.Servers, ServerConfig{ID: "b", GameServer: "h:2", RconPassword: "p2", Kind: KindGunGame})
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	again, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("saved config no longer loads: %v", err)
	}
	if len(again.Servers) != 2 || again.Servers[1].ID != "b" {
		t.Fatalf("round trip lost servers: %+v", again.Servers)
	}
	// The rewritten file must be the new shape, without the legacy top-level keys.
	raw := map[string]any{}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, found := raw["game_server"]; found {
		t.Error("saved config still carries the legacy game_server key")
	}
}

func TestEnsureConfigCreatesOnceAndLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	created, token, err := EnsureConfig(path)
	if err != nil || !created || len(token) != 32 {
		t.Fatalf("first run: created=%v token=%q err=%v", created, token, err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("starter config must load without servers: %v", err)
	}
	if cfg.AuthToken != token || len(cfg.Servers) != 0 || cfg.Listen != "127.0.0.1:8080" {
		t.Errorf("unexpected starter config: %+v", cfg)
	}
	created, again, err := EnsureConfig(path)
	if err != nil || created || again != "" {
		t.Errorf("existing config must be left alone: created=%v token=%q err=%v", created, again, err)
	}
}
