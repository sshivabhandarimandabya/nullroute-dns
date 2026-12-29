// Command nullroutedns-server runs the NullRoute DNS backend: HTTP API,
// dashboard hosting, DNS-over-HTTPS, optional DNS-over-TLS, filter-list
// hot reload, and hourly housekeeping.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nullroutedns/server/internal/api"
	"nullroutedns/server/internal/config"
	"nullroutedns/server/internal/dnssrv"
	"nullroutedns/server/internal/dnsup"
	"nullroutedns/server/internal/hub"
	"nullroutedns/server/internal/lists"
	"nullroutedns/server/internal/store"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if err := run(); err != nil {
		log.Fatalf("fatal: %v", err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	ls, err := lists.Open(cfg.ListsDir)
	if err != nil {
		return err
	}
	router, err := dnsup.NewRouter(cfg.Upstreams, cfg.ProviderUpstreams)
	if err != nil {
		return err
	}

	h := hub.New()
	logger := dnssrv.NewLogger(st, h)
	engine := dnssrv.NewEngine(st, ls, router, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Start(ctx)

	cat := ls.Snapshot()
	log.Printf("%s starting: %d filter lists, %d unique list entries", cfg.Brand, len(cat.Lists()), cat.TotalDomains())
	log.Printf("DoH base URL: %s | default upstreams: %v", cfg.DoHBaseURL, router.DefaultUpstreams())
	for _, id := range router.Providers() {
		log.Printf("DNS provider pool %s: %v", id, router.ProviderUpstreams(id))
	}
	if len(router.Providers()) == 0 {
		log.Printf("note: no per-provider DNS pools are configured (set UPSTREAM_DNS_PRIVACY, UPSTREAM_DNS_SECURITY, UPSTREAM_DNS_PERFORMANCE, UPSTREAM_DNS_FILTERING); every device uses the default upstreams")
	}
	if cfg.DoHBaseURL == cfg.PublicURL+"/dns-query" && len(cfg.DoHHosts) == 0 {
		log.Printf("note: DoH is served on the dashboard host at /dns-query/<profile>; set DOH_BASE_URL and DOH_HOSTS for a dedicated dns.<domain> endpoint")
	}

	if cfg.DotListen != "" {
		if cfg.DotCertFile == "" || cfg.DotKeyFile == "" {
			return errors.New("DOT_LISTEN requires DOT_CERT_FILE and DOT_KEY_FILE")
		}
		if cfg.DoTHostnameSuffix == "" {
			return errors.New("DOT_LISTEN requires DOT_HOSTNAME_SUFFIX")
		}
		go func() {
			if err := engine.ServeDoT(ctx, cfg.DotListen, cfg.DotCertFile, cfg.DotKeyFile, cfg.DoTHostnameSuffix); err != nil {
				log.Printf("DNS-over-TLS stopped: %v", err)
			}
		}()
	}

	reload := func(force bool) {
		if !force {
			changed, err := ls.ReloadIfChanged()
			if err != nil {
				log.Printf("list reload check failed: %v", err)
				return
			}
			if !changed {
				return
			}
		} else if err := ls.Reload(); err != nil {
			log.Printf("list reload failed: %v", err)
			return
		}
		engine.InvalidateAll()
		devices, err := st.BumpAllRules(time.Now().Unix())
		if err != nil {
			log.Printf("rules version bump after list reload failed: %v", err)
			return
		}
		for _, d := range devices {
			payload, _ := json.Marshal(map[string]any{
				"profile_id":           d.ID,
				"account_id":           d.AccountID,
				"rules_version":        d.RulesVersion,
				"rules_updated_at":     d.RulesUpdatedAt,
				"lists_changed":        true,
				"custom_rules_changed": false,
			})
			h.PublishRules(d.ID, payload)
		}
		cat := ls.Snapshot()
		log.Printf("filter lists reloaded: %d lists, %d entries, %d profiles notified", len(cat.Lists()), cat.TotalDomains(), len(devices))
	}

	apiSrv := api.New(cfg, st, ls, engine, h)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      0, // long-lived SSE streams and slow DoH clients
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	log.Printf("HTTP listening on %s", ln.Addr())

	// Housekeeping: periodic list reload check and data retention cleanup.
	go func() {
		reloadTicker := time.NewTicker(cfg.ReloadInterval)
		defer reloadTicker.Stop()
		cleanupTicker := time.NewTicker(10 * time.Minute)
		defer cleanupTicker.Stop()
		cleanup := func() {
			res, err := st.Cleanup(time.Now().Unix(), cfg.QueryRetentionHours)
			if err != nil {
				log.Printf("housekeeping failed: %v", err)
				return
			}
			if res.ExpiredQueries > 0 || res.ExpiredSessions > 0 || res.UnusedAccounts > 0 {
				log.Printf("housekeeping: removed %d expired queries, %d sessions, %d unused accounts", res.ExpiredQueries, res.ExpiredSessions, res.UnusedAccounts)
			}
		}
		cleanup()
		for {
			select {
			case <-ctx.Done():
				return
			case <-reloadTicker.C:
				reload(false)
			case <-cleanupTicker.C:
				cleanup()
			}
		}
	}()

	// SIGHUP forces an immediate filter-list reload.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hup:
				reload(true)
			}
		}
	}()

	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	select {
	case <-ctx.Done():
		log.Printf("shutdown signal received")
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http server error: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	logger.Close()
	log.Printf("stopped cleanly")
	return nil
}
