package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Server is one administered game server: its RCON connection, its log hub,
// its ban list and (for GunGame servers) its database reader.
type Server struct {
	cfg   ServerConfig
	rc    *RconClient
	hub   *Hub
	bans  *BanList
	stats *Stats
	stop  context.CancelFunc

	mu      sync.Mutex
	summary A2SSummary // what the server list shows, refreshed by a2sLoop
}

// A2SSummary is the cheap public view of a server: no RCON needed, so a server
// whose password is wrong still shows up as online with its map and players.
type A2SSummary struct {
	Online     bool      `json:"online"`
	Hostname   string    `json:"hostname"`
	Map        string    `json:"map"`
	Players    int       `json:"players"`
	MaxPlayers int       `json:"max_players"`
	Bots       int       `json:"bots"`
	PingMS     int       `json:"ping_ms"`
	CheckedAt  time.Time `json:"checked_at"`
}

func (s *Server) setSummary(sum A2SSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary = sum
}

func (s *Server) Summary() A2SSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summary
}

// ServerRow is one row of GET /api/servers. It deliberately carries no
// credentials: only whether each optional feature is configured.
type ServerRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Addr        string `json:"addr"`
	Kind        string `json:"kind"`
	MapsCommand string `json:"maps_command,omitempty"`
	BansFile    string `json:"bans_file,omitempty"`
	HasRcon     bool   `json:"has_rcon"`
	HasStats    bool   `json:"has_stats"`
	A2SSummary
}

func (s *Server) Row() ServerRow {
	return ServerRow{
		ID:          s.cfg.ID,
		Name:        s.cfg.Name,
		Addr:        s.cfg.GameServer,
		Kind:        s.cfg.Kind,
		MapsCommand: s.cfg.MapsCommand,
		BansFile:    s.cfg.BansFile,
		HasRcon:     s.cfg.RconPassword != "",
		HasStats:    s.cfg.MySQLDSN != "",
		A2SSummary:  s.Summary(),
	}
}

// Registry owns every server and the config file they came from.
type Registry struct {
	mu      sync.RWMutex
	servers map[string]*Server
	order   []string
	cfg     *Config
	path    string
}

func NewRegistry(cfg *Config, path string) *Registry {
	r := &Registry{servers: map[string]*Server{}, cfg: cfg, path: path}
	for _, sc := range cfg.Servers {
		r.start(sc)
	}
	return r
}

// start builds a server and launches its three loops. Caller holds no lock:
// start is only reached from NewRegistry or from Upsert, which locks itself.
func (r *Registry) start(sc ServerConfig) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:   sc,
		rc:    NewRconClient(sc.GameServer, sc.RconPassword),
		hub:   NewHub(5000),
		bans:  LoadBans(sc.BansFile),
		stats: NewStats(sc.MySQLDSN),
		stop:  cancel,
	}
	s.hub.SetBanEnforcement(s.bans, func(userid int) {
		if _, err := s.rc.Exec(fmt.Sprintf("kickid %d", userid)); err != nil {
			log.Printf("[%s] ban enforcement: kickid %d failed: %v", sc.ID, userid, err)
		}
	})
	r.mu.Lock()
	if _, exists := r.servers[sc.ID]; !exists {
		r.order = append(r.order, sc.ID)
	}
	r.servers[sc.ID] = s
	ingest := r.cfg.IngestURL(sc.ID)
	r.mu.Unlock()

	go logAddressLoop(ctx, s, ingest)
	go a2sLoop(ctx, s)
	go statusLoop(ctx, s)
	return s
}

func (r *Registry) Get(id string) (*Server, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.servers[id]
	return s, ok
}

// List returns the servers in config order.
func (r *Registry) List() []*Server {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Server, 0, len(r.order))
	for _, id := range r.order {
		if s, ok := r.servers[id]; ok {
			out = append(out, s)
		}
	}
	return out
}

// Upsert adds or replaces a server and persists the config. An existing server
// is stopped first so its loops don't keep talking to the old address.
func (r *Registry) Upsert(sc ServerConfig) error {
	if !ValidID(sc.ID) {
		return fmt.Errorf("invalid id %q", sc.ID)
	}
	// The bans file path never comes from the API: a client-chosen path could write anywhere.
	sc.BansFile = ""
	old, exists := r.Get(sc.ID)
	if exists {
		sc.BansFile = old.cfg.BansFile
	}
	sc.fill()
	if exists {
		old.stop()
	}
	r.start(sc)
	return r.persist()
}

// IngestBase returns the public base URL the game servers post their logs to.
func (r *Registry) IngestBase() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cfg.IngestBaseURL
}

// SetIngestBase stores the new base URL and restarts every server so each one
// registers its log address again with it.
func (r *Registry) SetIngestBase(base string) error {
	r.mu.Lock()
	r.cfg.IngestBaseURL = base
	r.mu.Unlock()
	for _, s := range r.List() {
		s.stop()
		r.start(s.cfg)
	}
	return r.persist()
}

// Remove stops a server and drops it from the config.
func (r *Registry) Remove(id string) error {
	s, ok := r.Get(id)
	if !ok {
		return fmt.Errorf("unknown server %q", id)
	}
	s.stop()
	r.mu.Lock()
	delete(r.servers, id)
	kept := r.order[:0]
	for _, other := range r.order {
		if other != id {
			kept = append(kept, other)
		}
	}
	r.order = kept
	r.mu.Unlock()
	return r.persist()
}

// persist rewrites config.json from the live servers, keeping their order.
func (r *Registry) persist() error {
	r.mu.Lock()
	servers := make([]ServerConfig, 0, len(r.order))
	for _, id := range r.order {
		if s, ok := r.servers[id]; ok {
			servers = append(servers, s.cfg)
		}
	}
	r.cfg.Servers = servers
	cfg, path := r.cfg, r.path
	r.mu.Unlock()
	if path == "" {
		return nil // tests and dry runs: nothing to write to
	}
	return cfg.Save(path)
}

// Ordered ids, handy for tests and logs.
func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

// serverFrom resolves the {id} path value; it writes the 404 itself.
func serverFrom(r *Registry, w http.ResponseWriter, req *http.Request) (*Server, bool) {
	id := req.PathValue("id")
	s, ok := r.Get(id)
	if !ok {
		http.Error(w, "unknown server", http.StatusNotFound)
		return nil, false
	}
	return s, true
}

// sortedIDs is only used by tests that don't care about config order.
func sortedIDs(r *Registry) []string {
	ids := r.IDs()
	sort.Strings(ids)
	return ids
}
