package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
	"cncverse-service/internal/meta"
	"cncverse-service/internal/provider"
)

type Server struct {
	providers    map[string]provider.Provider
	sessionMgr   *client.SessionManager
	resolver     *client.DomainResolver
	mainURL      string
	cacheMu      sync.RWMutex
	cache        map[string]cacheEntry
	hlsMasterMu  sync.Mutex
	originSecret string
	tmdb         *meta.TMDBClient
	stopPruner   chan struct{}
}

type cacheEntry struct {
	val       any
	expiresAt time.Time
}

const maxCacheEntries = 10000

func NewServer(
	providers map[string]provider.Provider,
	sessionMgr *client.SessionManager,
	resolver *client.DomainResolver,
	mainURL string,
) *Server {
	s := &Server{
		providers:   providers,
		sessionMgr:  sessionMgr,
		resolver:    resolver,
		mainURL:     mainURL,
		cache:       make(map[string]cacheEntry),
		stopPruner:  make(chan struct{}),
	}
	s.startCachePruner(5 * time.Minute)
	return s
}

func (s *Server) Close() {
	if s.stopPruner != nil {
		select {
		case <-s.stopPruner:
		default:
			close(s.stopPruner)
		}
	}
}

func (s *Server) startCachePruner(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.pruneCache()
			case <-s.stopPruner:
				return
			}
		}
	}()
}

func (s *Server) pruneCache() {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	now := time.Now()
	for k, entry := range s.cache {
		if now.After(entry.expiresAt) {
			delete(s.cache, k)
		}
	}
}

func (s *Server) SetOriginSecret(secret string) {
	s.originSecret = secret
}

func (s *Server) SetTMDBKey(key string) {
	if key != "" {
		s.tmdb = meta.NewTMDBClient(key)
	}
}

func (s *Server) getCache(key string) (any, bool) {
	s.cacheMu.RLock()
	defer s.cacheMu.RUnlock()
	entry, ok := s.cache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.val, true
}

func (s *Server) setCache(key string, val any, ttl time.Duration) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	// If at cap, aggressively prune expired items
	if len(s.cache) >= maxCacheEntries {
		now := time.Now()
		for k, entry := range s.cache {
			if now.After(entry.expiresAt) {
				delete(s.cache, k)
			}
		}
		// If still at cap, evict 10% of entries to keep memory strictly bounded
		if len(s.cache) >= maxCacheEntries {
			count := 0
			for k := range s.cache {
				delete(s.cache, k)
				count++
				if count >= maxCacheEntries/10 {
					break
				}
			}
		}
	}

	s.cache[key] = cacheEntry{
		val:       val,
		expiresAt: time.Now().Add(ttl),
	}
}

func jsonResponse(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func errorResponse(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}

// HandleHealth returns server status and registered providers.
func (s *Server) HandleHealth(w http.ResponseWriter, r *http.Request) {
	provList := make([]string, 0, len(s.providers))
	for k := range s.providers {
		provList = append(provList, k)
	}

	jsonResponse(w, http.StatusOK, map[string]any{
		"status":    "healthy",
		"version":   "v1.2.3-videohash",
		"timestamp": time.Now().Unix(),
		"providers": provList,
	})
}

// HandleSearch handles GET /v1/search?q={query}&provider={nf|hs|pv|disney}
func (s *Server) HandleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'q' query parameter")
		return
	}

	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provKey != "" {
		p, ok := s.providers[provKey]
		if !ok {
			errorResponse(w, http.StatusBadRequest, fmt.Sprintf("unsupported provider: %s", provKey))
			return
		}

		cacheKey := fmt.Sprintf("search:%s:%s", p.Name(), q)
		if cached, ok := s.getCache(cacheKey); ok {
			jsonResponse(w, http.StatusOK, cached)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		results, err := p.Search(ctx, q)
		if err != nil {
			GlobalTelemetry.Log("backend", "ERROR", "Search", fmt.Sprintf("Failed search provider=%s query='%s': %v", provKey, q, err), nil)
			errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("search failed: %v", err))
			return
		}

		GlobalTelemetry.Log("backend", "INFO", "Search", fmt.Sprintf("Search query='%s' provider=%s returned %d items", q, provKey, len(results)), nil)
		if len(results) > 0 {
			s.setCache(cacheKey, results, 30*time.Minute)
		}
		jsonResponse(w, http.StatusOK, results)
		return
	}

	// Multi-provider aggregate search across all distinct mirror providers
	distinct := make(map[string]provider.Provider)
	for _, p := range s.providers {
		distinct[p.Name()] = p
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var aggregated []core.SearchItem

	for _, p := range distinct {
		wg.Add(1)
		go func(prov provider.Provider) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()

			res, err := prov.Search(ctx, q)
			if err == nil && len(res) > 0 {
				mu.Lock()
				aggregated = append(aggregated, res...)
				mu.Unlock()
			}
		}(p)
	}

	wg.Wait()
	jsonResponse(w, http.StatusOK, aggregated)
}

// HandleInfo handles GET /v1/info?id={id}&provider={nf|hs|pv|disney}
func (s *Server) HandleInfo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'id' query parameter")
		return
	}

	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["nf"]
	}
	if p == nil {
		errorResponse(w, http.StatusBadRequest, "invalid or unconfigured provider")
		return
	}

	cacheKey := fmt.Sprintf("info:%s:%s", p.Name(), id)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	infoCtx, infoCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer infoCancel()

	details, err := p.GetDetails(infoCtx, id)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "Info", fmt.Sprintf("Failed info id=%s: %v", id, err), nil)
		errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed fetching details: %v", err))
		return
	}

	GlobalTelemetry.Log("backend", "INFO", "Info", fmt.Sprintf("Resolved info id=%s title='%s' eps=%d", id, details.Title, len(details.Episodes)), nil)
	if details != nil && details.Title != "" {
		s.setCache(cacheKey, details, 1*time.Hour)
	}

	jsonResponse(w, http.StatusOK, details)
}

// HandleResolve handles GET /v1/resolve?id={id}&title={title}&provider={nf|hs|pv|disney}
func (s *Server) HandleResolve(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'id' query parameter")
		return
	}
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	if title == "" {
		title = id
	}

	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["nf"]
	}
	if p == nil {
		errorResponse(w, http.StatusBadRequest, "invalid or unconfigured provider")
		return
	}

	cacheKey := fmt.Sprintf("resolve:%s:%s:%s", p.Name(), id, title)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	resolveCtx, resolveCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer resolveCancel()

	res, err := p.Resolve(resolveCtx, id, title)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "Resolve", fmt.Sprintf("Failed resolve id=%s title='%s': %v", id, title, err), nil)
		errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("resolution failed: %v", err))
		return
	}

	// Gate: verify that results are not empty and not placeholder before caching
	if res != nil && len(res.Sources) > 0 {
		isPlaceholder := false
		for _, s := range res.Sources {
			if strings.Contains(s.URL, "in=unknown") || strings.Contains(s.URL, "/files/220884/") {
				isPlaceholder = true
				break
			}
		}
		if !isPlaceholder {
			s.setCache(cacheKey, res, 1*time.Hour)
			GlobalTelemetry.Log("backend", "INFO", "Resolve", fmt.Sprintf("Resolved genuine streams id=%s title='%s' sources=%d", id, title, len(res.Sources)), nil)
		} else {
			GlobalTelemetry.Log("backend", "WARN", "Resolve", fmt.Sprintf("Placeholder detected in resolve output for id=%s, skipping cache", id), nil)
		}
	}

	jsonResponse(w, http.StatusOK, res)
}

// HandleFeed handles GET /v1/feed?provider={nf|pv|hs|dp}
// Returns the live, dynamic upstream category sliders for the requested provider.
func (s *Server) HandleFeed(w http.ResponseWriter, r *http.Request) {
	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provKey == "" {
		provKey = "nf"
	}

	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["nf"]
	}
	if p == nil {
		errorResponse(w, http.StatusBadRequest, "invalid or unconfigured provider")
		return
	}

	cacheKey := fmt.Sprintf("feed:%s", p.Name())
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	feedCtx, feedCancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer feedCancel()

	feed, err := p.GetFeed(feedCtx)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "Feed", fmt.Sprintf("Failed fetching feed provider=%s: %v", provKey, err), nil)
		errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed fetching feed: %v", err))
		return
	}

	GlobalTelemetry.Log("backend", "INFO", "Feed", fmt.Sprintf("Resolved genuine feed provider=%s sections=%d", provKey, len(feed.Sections)), nil)
	if feed != nil && len(feed.Sections) > 0 {
		s.setCache(cacheKey, feed, 30*time.Minute)
	}

	jsonResponse(w, http.StatusOK, feed)
}
// HandleOnlineSubtitles handles GET /v1/subtitles?query={title}
func (s *Server) HandleOnlineSubtitles(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'query' parameter")
		return
	}

	cacheKey := fmt.Sprintf("subtitles:%s", q)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	results, err := provider.SearchOnlineSubtitles(ctx, q)
	if err != nil {
		GlobalTelemetry.Log("backend", "WARN", "Subtitles", fmt.Sprintf("Online subtitles lookup note for '%s': %v", q, err), nil)
		jsonResponse(w, http.StatusOK, []core.OnlineSubtitleItem{})
		return
	}

	GlobalTelemetry.Log("backend", "INFO", "Subtitles", fmt.Sprintf("Found %d online subtitles for query='%s'", len(results), q), nil)
	if len(results) > 0 {
		s.setCache(cacheKey, results, 2*time.Hour)
	}

	jsonResponse(w, http.StatusOK, results)
}


// HandleHLSPlaylist handles GET /v1/hls/playlist.m3u8?id={id}&provider={prov}&q={quality}
// Master request (no q): fetches master via pinned proxy, rewrites variants to backend relay URLs.
// Child request (q given): fetches variant child playlist via pinned proxy, rewrites .woff segments to absolute CDN URLs.
func (s *Server) HandleHLSPlaylist(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		http.Error(w, "missing 'id' query parameter", http.StatusBadRequest)
		return
	}

	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provKey == "" {
		provKey = "nf"
	}
	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["nf"]
	}
	if p == nil {
		http.Error(w, "unconfigured provider", http.StatusBadRequest)
		return
	}

	quality := strings.TrimSpace(r.URL.Query().Get("q"))
	isChild := r.URL.Query().Get("child") == "1" || r.URL.Query().Get("child") == "true"

	// Self base URL for rewriting variant URLs in the master
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	host := r.Host
	if xfh := r.Header.Get("X-Forwarded-Host"); xfh != "" {
		host = xfh
	}
	selfBase := fmt.Sprintf("%s://%s", scheme, host)

	// Cache key for master / child
	cacheKey := fmt.Sprintf("hls:%s:%s:q=%s:child=%t:%s", provKey, id, quality, isChild, host)
	if cached, ok := s.getCache(cacheKey); ok {
		if body, ok := cached.([]byte); ok {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	// Safety for MXPlayer: MXPlayer streams are direct CloudFront HLS, never NetMirror player.php
	if provKey == "desktop_mx" || provKey == "mx" || provKey == "mxplayer" {
		cleanID := strings.TrimPrefix(id, "cnc_")
		cleanID = strings.TrimPrefix(cleanID, "mx_")
		res, err := p.Resolve(ctx, cleanID, "")
		if err == nil && res != nil && len(res.Sources) > 0 {
			targetURL := res.Sources[0].URL
			for _, src := range res.Sources {
				if quality != "" && strings.EqualFold(src.Quality, quality) {
					targetURL = src.URL
					break
				}
			}
			http.Redirect(w, r, targetURL, http.StatusFound)
			return
		}
		// Direct CloudFront fallback
		hlsVariant := "high"
		if quality == "720p" {
			hlsVariant = "main"
		} else if quality == "480p" {
			hlsVariant = "base"
		}
		cfURL := fmt.Sprintf("https://d3sgzbosmwirao.cloudfront.net/video/%s/4/hls/h264_%s.m3u8", cleanID, hlsVariant)
		http.Redirect(w, r, cfURL, http.StatusFound)
		return
	}

	parsedMaster, err := provider.FetchGenuineMasterWithRetry(ctx, s.sessionMgr, s.resolver, s.mainURL, p.OTT(), id)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "HLS", fmt.Sprintf("Failed fetching master id=%s prov=%s: %v", id, provKey, err), nil)
		http.Error(w, fmt.Sprintf("failed resolving genuine master: %v", err), http.StatusInternalServerError)
		return
	}
	s.setCache(fmt.Sprintf("master:%s:%s", provKey, id), parsedMaster, 45*time.Minute)

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")

	if !isChild {
		// Serve rewritten master playlist with full audio tracks and quality variants
		// In production, variant stream URLs route through Cloudflare Worker gateway (backend.hprime.xyz).
		// (or through selfBase when running locally in test/dev mode).
		variantBase := "https://backend.hprime.xyz"
		if strings.Contains(r.Host, "localhost") || strings.Contains(r.Host, "127.0.0.1") {
			variantBase = selfBase
		}

		rewritten := provider.RewriteMasterPlaylist(parsedMaster, variantBase, id, provKey, quality)
		s.setCache(cacheKey, rewritten, 45*time.Minute)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rewritten)
		return
	}

	// Serve child playlist for selected quality
	var targetVariant string
	for _, v := range parsedMaster.Variants {
		if strings.EqualFold(v.Quality, quality) {
			targetVariant = v.URL
			break
		}
	}
	if targetVariant == "" && len(parsedMaster.Variants) > 0 {
		targetVariant = parsedMaster.Variants[0].URL
	}
	if targetVariant == "" {
		http.Error(w, "no matching variant found in master", http.StatusNotFound)
		return
	}

	relayBase := "https://backend.hprime.xyz/v1/hls/segment"
	if strings.Contains(r.Host, "localhost") || strings.Contains(r.Host, "127.0.0.1") {
		relayBase = selfBase + "/v1/hls/segment"
	}

	childBytes, err := provider.FetchAndRewriteChildPlaylist(ctx, parsedMaster.PinnedPS, targetVariant, relayBase)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "HLS", fmt.Sprintf("Failed rewriting child id=%s q=%s: %v", id, quality, err), nil)
		http.Error(w, fmt.Sprintf("failed fetching child playlist: %v", err), http.StatusInternalServerError)
		return
	}

	s.setCache(cacheKey, childBytes, 45*time.Minute)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(childBytes)
}

// HandleHLSAudioPlaylist handles GET /v1/hls/audio.m3u8?id={id}&provider={prov}&url={upstream_audio_url}
func (s *Server) HandleHLSAudioPlaylist(w http.ResponseWriter, r *http.Request) {
	rawAudioURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawAudioURL == "" {
		http.Error(w, "missing 'url' parameter", http.StatusBadRequest)
		return
	}

	id := strings.TrimSpace(r.URL.Query().Get("id"))
	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provKey == "" {
		provKey = "desktop_nf"
	}

	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	host := r.Host
	if xfh := r.Header.Get("X-Forwarded-Host"); xfh != "" {
		host = xfh
	}
	selfBase := fmt.Sprintf("%s://%s", scheme, host)

	cacheKey := fmt.Sprintf("hls:audio:%s:%s", provKey, rawAudioURL)
	if cached, ok := s.getCache(cacheKey); ok {
		if body, ok := cached.([]byte); ok {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
	}

	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["desktop_nf"]
	}
	if p == nil {
		http.Error(w, "provider unavailable", http.StatusNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var parsedMaster *provider.ParsedMaster
	if cachedM, ok := s.getCache(fmt.Sprintf("master:%s:%s", provKey, id)); ok {
		if pm, ok := cachedM.(*provider.ParsedMaster); ok {
			parsedMaster = pm
		}
	}
	if parsedMaster == nil {
		var err error
		parsedMaster, err = provider.FetchGenuineMasterWithRetry(ctx, s.sessionMgr, s.resolver, s.mainURL, p.OTT(), id)
		if err != nil {
			GlobalTelemetry.Log("backend", "ERROR", "HLS", fmt.Sprintf("Failed fetching master audio id=%s: %v", id, err), nil)
			http.Error(w, fmt.Sprintf("failed resolving genuine master audio: %v", err), http.StatusInternalServerError)
			return
		}
		s.setCache(fmt.Sprintf("master:%s:%s", provKey, id), parsedMaster, 45*time.Minute)
	}
	relayBase := "https://backend.hprime.xyz/v1/hls/segment"
	if strings.Contains(r.Host, "localhost") || strings.Contains(r.Host, "127.0.0.1") {
		relayBase = selfBase + "/v1/hls/segment"
	}

	audioBytes, err := provider.FetchAndRewriteChildPlaylist(ctx, parsedMaster.PinnedPS, rawAudioURL, relayBase)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "HLS", fmt.Sprintf("Failed child audio playlist url=%s: %v", rawAudioURL, err), nil)
		http.Error(w, fmt.Sprintf("failed rewriting child audio playlist: %v", err), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	s.setCache(cacheKey, audioBytes, 45*time.Minute)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(audioBytes)
}

// HandleHLSSegment proxies video segments (.jpg/.ts) from upstream CDNs with caching.
// GET /v1/hls/segment?url={escaped_upstream_url}
func (s *Server) HandleHLSSegment(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		http.Error(w, "missing 'url' query parameter", http.StatusBadRequest)
		return
	}

	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		http.Error(w, "invalid segment url", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 30 * time.Second}

	primaryReferer := strings.TrimRight(s.mainURL, "/") + "/"
	if strings.TrimSpace(s.mainURL) == "" {
		primaryReferer = "https://net52.cc/"
	}

	refererCandidates := []string{primaryReferer}
	if !strings.EqualFold(primaryReferer, "https://net52.cc/") {
		refererCandidates = append(refererCandidates, "https://net52.cc/")
	}
	if !strings.EqualFold(primaryReferer, "https://netmirror.app/") {
		refererCandidates = append(refererCandidates, "https://netmirror.app/")
	}

	rangeHdr := r.Header.Get("Range")

	var resp *http.Response
	for _, ref := range refererCandidates {
		req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
		if err != nil {
			http.Error(w, "failed building segment request", http.StatusInternalServerError)
			return
		}

		if rangeHdr != "" {
			req.Header.Set("Range", rangeHdr)
		}

		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
		req.Header.Set("Referer", ref)

		curResp, err := client.Do(req)
		if err != nil {
			continue
		}

		if curResp.StatusCode == http.StatusOK || curResp.StatusCode == http.StatusPartialContent {
			resp = curResp
			break
		}

		// If upstream rejected (e.g. 404 or 403 due to referer restriction), try next candidate
		curResp.Body.Close()
	}

	if resp == nil {
		req, _ := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
		req.Header.Set("Referer", primaryReferer)
		if rangeHdr != "" {
			req.Header.Set("Range", rangeHdr)
		}
		var err error
		resp, err = client.Do(req)
		if err != nil {
			http.Error(w, fmt.Sprintf("upstream segment fetch failed: %v", err), http.StatusBadGateway)
			return
		}
	}
	defer resp.Body.Close()

	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "*")
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	w.Header().Set("Content-Type", "video/mp2t")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	w.Header().Set("Accept-Ranges", "bytes")

	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// SetupRoutes registers all endpoints with standard CORS and recovery wrappers.
func (s *Server) SetupRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.HandleHealth)
	mux.HandleFunc("/v1/search", s.HandleSearch)
	mux.HandleFunc("/v1/info", s.HandleInfo)
	mux.HandleFunc("/v1/resolve", s.HandleResolve)
	mux.HandleFunc("/v1/feed", s.HandleFeed)
	mux.HandleFunc("/v1/hls/playlist.m3u8", s.HandleHLSPlaylist)
	mux.HandleFunc("/v1/hls/audio.m3u8", s.HandleHLSAudioPlaylist)
	mux.HandleFunc("/v1/hls/segment/", s.HandleHLSSegment)
	mux.HandleFunc("/v1/hls/segment", s.HandleHLSSegment)
	mux.HandleFunc("/v1/hls/segment.ts", s.HandleHLSSegment)
	mux.HandleFunc("/v1/subtitles", s.HandleOnlineSubtitles)
	// Stremio Addon Protocol v3 Endpoints
	mux.HandleFunc("/manifest.json", s.HandleStremioManifest)
	mux.HandleFunc("/catalog/", s.HandleStremioCatalog)
	mux.HandleFunc("/meta/", s.HandleStremioMeta)
	mux.HandleFunc("/stream/", s.HandleStremioStream)
	mux.HandleFunc("/subtitles/", s.HandleStremioSubtitles)
	mux.HandleFunc("/collections.json", s.HandleNuvioCollections)
	mux.HandleFunc("/nuvio/collections.json", s.HandleNuvioCollections)
	mux.HandleFunc("/v1/telemetry", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			s.HandleIngestTelemetry(w, r)
		} else {
			s.HandleGetTelemetry(w, r)
		}
	})
	mux.HandleFunc("/v1/logs", s.HandlePlainLogs)

	// Backward compatibility legacy routes
	mux.HandleFunc("/api/cookie", s.HandleLegacyCookie)
	mux.HandleFunc("/api/search", s.HandleLegacySearch)
	mux.HandleFunc("/api/post", s.HandleLegacyPost)
	mux.HandleFunc("/api/streams", s.HandleLegacyStreams)

	// Global CORS & Origin Protection wrapper
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		// Enforce X-Origin-Secret verification if configured on private/admin endpoints.
		// Public media streaming, Stremio catalog/stream routes, and health checks are always allowed.
		isPublic := r.URL.Path == "/health" || r.URL.Path == "/ping" ||
			strings.HasPrefix(r.URL.Path, "/v1/hls/") ||
			strings.HasPrefix(r.URL.Path, "/stream/") ||
			strings.HasPrefix(r.URL.Path, "/manifest") ||
			strings.HasPrefix(r.URL.Path, "/catalog/") ||
			strings.HasPrefix(r.URL.Path, "/meta/") ||
			strings.HasPrefix(r.URL.Path, "/v1/feed") ||
			strings.HasPrefix(r.URL.Path, "/v1/search") ||
			strings.HasPrefix(r.URL.Path, "/v1/info")

		if s.originSecret != "" && !isPublic {
			reqSecret := r.Header.Get("X-Origin-Secret")
			if reqSecret == "" || reqSecret != s.originSecret {
				http.Error(w, "Forbidden: Direct origin access blocked. Requests must originate from Edge Worker Gateway.", http.StatusForbidden)
				return
			}
		}

		mux.ServeHTTP(w, r)
	})
}
