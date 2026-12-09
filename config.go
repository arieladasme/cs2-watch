package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type QuickCommand struct {
	Label string `json:"label"`
	// Optional translation key (see web/src/lib/i18n.svelte.js). The panel falls back
	// to Label, so a command of your own still shows whatever you typed.
	LabelKey string `json:"label_key,omitempty"`
	Command  string `json:"command"`
}

// ServerConfig is one game server the panel administers.
type ServerConfig struct {
	ID            string         `json:"id"`                       // slug used in URLs and in the config
	Name          string         `json:"name,omitempty"`           // shown in the list; falls back to the A2S hostname
	Kind          string         `json:"kind,omitempty"`           // "gungame" unlocks the stats tab and the map list; anything else is generic
	GameServer    string         `json:"game_server"`              // host:port
	RconPassword  string         `json:"rcon_password"`            //
	QuickCommands []QuickCommand `json:"quick_commands,omitempty"` // action-bar buttons
	Maps          []string       `json:"maps,omitempty"`           // static map list; maps_command wins over it
	MapsCommand   string         `json:"maps_command,omitempty"`   // RCON command listing maps ("name [workshop id]" per line)
	BansFile      string         `json:"bans_file,omitempty"`      // panel-enforced ban list, one per server
	MySQLDSN      string         `json:"mysql_dsn,omitempty"`      // game database for the stats tab: user:pass@tcp(host:3306)/db
}

const KindGunGame = "gungame"

type Config struct {
	Listen        string          `json:"listen"`          // panel bind address, default 127.0.0.1:8080
	AuthToken     string          `json:"auth_token"`      // static token for the panel API/SSE
	IngestBaseURL string          `json:"ingest_base_url"` // public base URL of this panel; each server posts to <base>/ingest/<id>
	Servers       []ServerConfig  `json:"servers"`
	legacy        *legacyTopLevel // single-server fields found in an old config, already folded into Servers
}

// legacyTopLevel are the pre-multi-server fields. They are still read so nobody
// has to rewrite a working config; Save() writes the new shape.
type legacyTopLevel struct {
	GameServer    string         `json:"game_server"`
	RconPassword  string         `json:"rcon_password"`
	IngestURL     string         `json:"ingest_url"`
	QuickCommands []QuickCommand `json:"quick_commands"`
	Maps          []string       `json:"maps"`
	MapsCommand   string         `json:"maps_command"`
	BansFile      string         `json:"bans_file"`
	MySQLDSN      string         `json:"mysql_dsn"`
}

var reSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ValidID reports whether an id is safe to put in a URL and in a file name.
func ValidID(id string) bool { return reSlug.MatchString(id) }

func defaultQuickCommands() []QuickCommand {
	return []QuickCommand{
		{Label: "End warmup", LabelKey: "cmdEndWarmup", Command: "mp_warmup_end"},
		{Label: "Restart round", LabelKey: "cmdRestartRound", Command: "mp_restartgame 1"},
		{Label: "Wake server", Command: "sv_hibernate_when_empty 0"},
		{Label: "Kick bots", Command: "bot_kick"},
	}
}

// fill applies the defaults a server can omit.
func (s *ServerConfig) fill() {
	if s.Kind == "" {
		s.Kind = "generic"
	}
	if s.BansFile == "" {
		s.BansFile = "bans-" + s.ID + ".json"
	}
	if len(s.QuickCommands) == 0 {
		s.QuickCommands = defaultQuickCommands()
	}
}

func (s ServerConfig) IsGunGame() bool { return s.Kind == KindGunGame }

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	var old legacyTopLevel
	_ = json.Unmarshal(data, &old) // same document, only the old field names
	if old.GameServer != "" {
		// Pre-multi-server config: fold it into the list instead of asking for a rewrite.
		cfg.legacy = &old
		cfg.Servers = append([]ServerConfig{{
			ID:            "default",
			Name:          "",
			Kind:          KindGunGame, // it is the config of a GunGame panel; the user can change it
			GameServer:    old.GameServer,
			RconPassword:  old.RconPassword,
			QuickCommands: old.QuickCommands,
			Maps:          old.Maps,
			MapsCommand:   old.MapsCommand,
			BansFile:      old.BansFile,
			MySQLDSN:      old.MySQLDSN,
		}}, cfg.Servers...)
		if cfg.IngestBaseURL == "" && old.IngestURL != "" {
			cfg.IngestBaseURL = strings.TrimSuffix(strings.TrimSuffix(old.IngestURL, "/"), "/ingest")
		}
	}

	if cfg.AuthToken == "" {
		return nil, fmt.Errorf("%s: auth_token is required", path)
	}
	seen := map[string]bool{}
	for i := range cfg.Servers {
		s := &cfg.Servers[i]
		if !ValidID(s.ID) {
			return nil, fmt.Errorf("%s: %q is not a valid server id (a-z, 0-9, - and _)", path, s.ID)
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("%s: duplicated server id %q", path, s.ID)
		}
		seen[s.ID] = true
		if s.GameServer == "" || s.RconPassword == "" {
			return nil, fmt.Errorf("%s: server %q needs game_server and rcon_password", path, s.ID)
		}
		s.fill()
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8080"
	}
	return &cfg, nil
}

// EnsureConfig writes a starter config when path does not exist: a random token and no
// servers, which are added from the panel. It never touches an existing file.
func EnsureConfig(path string) (created bool, token string, err error) {
	if _, statErr := os.Stat(path); statErr == nil {
		return false, "", nil
	} else if !os.IsNotExist(statErr) {
		return false, "", statErr
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return false, "", err
	}
	token = hex.EncodeToString(raw)
	cfg := &Config{
		Listen:        "127.0.0.1:8080",
		AuthToken:     token,
		IngestBaseURL: "http://127.0.0.1:8080",
		Servers:       []ServerConfig{},
	}
	return true, token, cfg.Save(path)
}

// Save rewrites the config in the new shape. Temp file + rename so a failure
// halfway through can't leave the panel without a config.
func (c *Config) Save(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cs2-watch-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// IngestURL is where a given server should POST its logs.
func (c *Config) IngestURL(id string) string {
	if c.IngestBaseURL == "" {
		return ""
	}
	return strings.TrimSuffix(c.IngestBaseURL, "/") + "/ingest/" + id
}
