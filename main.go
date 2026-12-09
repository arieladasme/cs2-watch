// cs2-watch: lightweight live-watch panel for CS2 servers (HLSW-style).
// Single binary; talks to each game server via RCON, A2S and logaddress_add_http.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

func main() {
	cfgPath := flag.String("config", "config.json", "path to config file")
	flag.Parse()

	created, token, err := EnsureConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	reg := NewRegistry(cfg, *cfgPath)

	mux := http.NewServeMux()
	registerAPI(mux, cfg, reg)
	registerStats(mux, cfg, reg)
	registerIngest(mux, cfg, reg)
	registerWeb(mux)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("cs2-watch listening on http://%s (%d server(s): %v)", cfg.Listen, len(reg.IDs()), reg.IDs())
	if created {
		// First run: the token travels in the URL fragment, which the browser never sends anywhere.
		url := fmt.Sprintf("http://%s/#token=%s", cfg.Listen, token)
		log.Printf("first run: created %s. Open %s to finish the setup", *cfgPath, url)
		openBrowser(url)
	}
	log.Fatal(srv.ListenAndServe())
}

// logAddressLoop registers this panel's /ingest/<id> endpoint on the game server
// and re-registers whenever POSTs stop for 60s (a server restart loses the
// registration). Re-adding the same URL is deduped server-side; an idle empty
// server just gets a harmless periodic re-add.
func logAddressLoop(ctx context.Context, s *Server, ingestURL string) {
	if ingestURL == "" {
		log.Printf("[%s] no ingest_base_url: live log is off for this server", s.cfg.ID)
		return
	}
	register := func() {
		if _, err := s.rc.Exec("log on"); err != nil {
			log.Printf("[%s] rcon: log on failed: %v (will retry)", s.cfg.ID, err)
			return
		}
		if _, err := s.rc.Exec(fmt.Sprintf("logaddress_add_http %q", ingestURL)); err != nil {
			log.Printf("[%s] rcon: logaddress_add_http failed: %v", s.cfg.ID, err)
			return
		}
		log.Printf("[%s] log ingestion registered at %s", s.cfg.ID, ingestURL)
	}
	register()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
			if time.Since(s.hub.LastPost()) > 60*time.Second {
				register()
			}
		}
	}
}

// openBrowser is best effort: the URL is already printed if this fails.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
