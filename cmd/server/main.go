package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cncverse-service/internal/api"
	"cncverse-service/internal/client"
	"cncverse-service/internal/config"
	"cncverse-service/internal/provider"
)

func main() {
	cfg := config.Load()
	log.Printf("[Main] Starting CNC Verse CDN Resolver on port %s", cfg.Port)
	log.Printf("[Main] Target base URL: %s, UserVer URL: %s", cfg.MainURL, cfg.UserVerURL)

	// Context for graceful shutdown and background tasks
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initial proxy setup
	var initialProxies = cfg.Proxies
	if len(initialProxies) == 0 {
		log.Println("[Main] No static proxies provided, fetching live proxies from Webshare API...")
		fetched, err := client.FetchWebshareProxies(ctx, cfg.WebshareTokens)
		if err == nil && len(fetched) > 0 {
			initialProxies = fetched
			log.Printf("[Main] Successfully loaded %d proxies from Webshare API", len(initialProxies))
		} else {
			log.Printf("[Main] Warning: Webshare API fetch failed (%v), starting without proxies", err)
		}
	}

	httpClient := client.NewHttpClient(initialProxies)
	sessionMgr := client.NewSessionManager(httpClient, cfg.MainURL, cfg.UserVerURL)

	// Start background proxy refresher if Webshare tokens are available (refresh every 30m)
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				log.Println("[ProxyRefresher] Refreshing proxies from Webshare API...")
				fresh, err := client.FetchWebshareProxies(ctx, cfg.WebshareTokens)
				if err == nil && len(fresh) > 0 {
					httpClient.UpdateProxies(fresh)
					log.Printf("[ProxyRefresher] Updated proxy pool with %d active proxies", len(fresh))
				} else {
					log.Printf("[ProxyRefresher] Failed refreshing proxies: %v", err)
				}
			}
		}
	}()

	// Start background cookie keepalive loop
	sessionMgr.StartKeepAlive(ctx)

	// Proactively warm up session bypass handshake on startup
	go func() {
		log.Println("[Main] Warming up session cookie in background...")
		warmCtx, warmCancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer warmCancel()
		cookie, err := sessionMgr.GetCookie(warmCtx)
		if err == nil {
			log.Printf("[Main] Proactive warmup succeeded! Cookie: %s...", cookie[:15])
		} else {
			log.Printf("[Main] Proactive warmup warning: %v", err)
		}
	}()

	resolver := client.NewDomainResolver(httpClient)

	// 1. Mobile Providers (CNC Verse Mobile)
	nfMobile := provider.NewNetflixProvider(cfg.MainURL, httpClient, sessionMgr)
	hsMobile := provider.NewHotStarProvider(cfg.MainURL, httpClient, sessionMgr)
	pvMobile := provider.NewPrimeVideoProvider(cfg.MainURL, httpClient, sessionMgr)
	dpMobile := provider.NewDisneyStudioProvider("disney", "DisneyM", cfg.MainURL, httpClient, sessionMgr)

	// 2. Desktop Providers (CNC Verse Desktop / NewTV API)
	nfDesktop := provider.NewDesktopProvider("Netflix", "nf", cfg.MainURL, "/mobile/search.php?s=", "/mobile/post.php?id=", "/mobile/episodes.php?s=", resolver, httpClient, sessionMgr)
	hsDesktop := provider.NewDesktopProvider("HotStar", "hs", cfg.MainURL, "/mobile/hs/search.php?s=", "/mobile/hs/post.php?id=", "/mobile/hs/episodes.php?s=", resolver, httpClient, sessionMgr)
	pvDesktop := provider.NewDesktopProvider("PrimeVideo", "pv", cfg.MainURL, "/mobile/pv/search.php?s=", "/mobile/pv/post.php?id=", "/mobile/pv/episodes.php?s=", resolver, httpClient, sessionMgr)
	dpDesktop := provider.NewDesktopProvider("Disney", "dp", cfg.MainURL, "/mobile/hs/search.php?s=", "/mobile/hs/post.php?id=", "/mobile/hs/episodes.php?s=", resolver, httpClient, sessionMgr)

	provMap := map[string]provider.Provider{
		// Mobile Aliases
		"nf":          nfMobile,
		"netflixm":    nfMobile,
		"hs":          hsMobile,
		"hotstarm":    hsMobile,
		"pv":          pvMobile,
		"primevideom": pvMobile,
		"dp":          dpMobile,
		"disneym":     dpMobile,

		// Desktop Aliases (NewTV)
		"desktop_nf": nfDesktop,
		"netflix":    nfDesktop,
		"desktop_hs": hsDesktop,
		"hotstar":    hsDesktop,
		"desktop_pv": pvDesktop,
		"primevideo": pvDesktop,
		"desktop_dp": dpDesktop,
		"disney":     dpDesktop,
	}
	server := api.NewServer(provMap)
	httpHandler := server.SetupRoutes()

	httpServer := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      httpHandler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[Main] Server error: %v", err)
		}
	}()

	log.Printf("[Main] Server listening on :%s (active proxies: %d)", cfg.Port, httpClient.ProxyCount())

	// Wait for OS shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	log.Println("[Main] Shutting down gracefully...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("[Main] Shutdown error: %v", err)
	}
	log.Println("[Main] Server stopped.")
}
