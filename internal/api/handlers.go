package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/core"
	"cncverse-service/internal/provider"
)

type Server struct {
	providers map[string]provider.Provider
	cacheMu   sync.RWMutex
	cache     map[string]cacheEntry
}

type cacheEntry struct {
	val       any
	expiresAt time.Time
}

func NewServer(providers map[string]provider.Provider) *Server {
	return &Server{
		providers: providers,
		cache:     make(map[string]cacheEntry),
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

// HandleHealth handles GET /health
func (s *Server) HandleHealth(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, http.StatusOK, map[string]any{
		"status":    "healthy",
		"timestamp": time.Now().Unix(),
		"providers": len(s.providers),
	})
}

// HandleSearch handles GET /v1/search?q={query}&provider={nf|hs|pv|disney|all}
func (s *Server) HandleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'q' query parameter")
		return
	}

	targetProv := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if targetProv == "" {
		targetProv = "all"
	}

	cacheKey := fmt.Sprintf("search:%s:%s", targetProv, query)
	if cached, ok := s.getCache(cacheKey); ok {
		GlobalTelemetry.Log("backend", "INFO", "Search", fmt.Sprintf("Cache HIT query='%s' prov=%s", query, targetProv), nil)
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	results := make([]core.SearchItem, 0)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for key, p := range s.providers {
		if targetProv != "all" && !strings.EqualFold(key, targetProv) {
			continue
		}
		wg.Add(1)
		go func(prov provider.Provider) {
			defer wg.Done()
			searchCtx, searchCancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer searchCancel()

			items, err := prov.Search(searchCtx, query)
			if err != nil {
				log.Printf("[Search] Provider %s search failed: %v", prov.Name(), err)
			} else if len(items) > 0 {
				mu.Lock()
				results = append(results, items...)
				mu.Unlock()
			}
		}(p)
	}

	wg.Wait()
	respPayload := map[string]any{
		"query":   query,
		"results": results,
		"count":   len(results),
	}
	GlobalTelemetry.Log("backend", "INFO", "Search", fmt.Sprintf("Resolved query='%s' prov=%s count=%d", query, targetProv, len(results)), nil)
	if len(results) > 0 {
		s.setCache(cacheKey, respPayload, 30*time.Minute)
	}
	jsonResponse(w, http.StatusOK, respPayload)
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
		// default to netflix if unspecified
		p = s.providers["nf"]
		if p == nil {
			errorResponse(w, http.StatusBadRequest, "invalid or unconfigured provider")
			return
		}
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
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	if id == "" || title == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'id' or 'title' query parameter")
		return
	}

	provKey := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	p, ok := s.providers[provKey]
	if !ok {
		p = s.providers["nf"]
		if p == nil {
			errorResponse(w, http.StatusBadRequest, "invalid or unconfigured provider")
			return
		}
	}

	cacheKey := fmt.Sprintf("resolve:%s:%s:%s", p.Name(), id, title)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}
	resolveCtx, resolveCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer resolveCancel()

	res, err := p.Resolve(resolveCtx, id, title)
	if err != nil {
		GlobalTelemetry.Log("backend", "ERROR", "Resolve", fmt.Sprintf("Failed resolve id=%s title='%s': %v", id, title, err), nil)
		errorResponse(w, http.StatusInternalServerError, fmt.Sprintf("resolution failed: %v", err))
		return
	}

	GlobalTelemetry.Log("backend", "INFO", "Resolve", fmt.Sprintf("Resolved streams id=%s title='%s' sources=%d", id, title, len(res.Sources)), nil)
	if res != nil && len(res.Sources) > 0 {
		s.setCache(cacheKey, res, 2*time.Hour)
	}
	jsonResponse(w, http.StatusOK, res)
}

// SetupRoutes registers handlers with standard CORS and recovery
func (s *Server) SetupRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.HandleHealth)
	mux.HandleFunc("/v1/search", s.HandleSearch)
	mux.HandleFunc("/v1/info", s.HandleInfo)
	mux.HandleFunc("/v1/resolve", s.HandleResolve)
	mux.HandleFunc("/v1/telemetry", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			s.HandleIngestTelemetry(w, r)
		} else {
			s.HandleGetTelemetry(w, r)
		}
	})
	mux.HandleFunc("/v1/logs", s.HandlePlainLogs)
	mux.HandleFunc("/api/cookie", s.HandleLegacyCookie)
	mux.HandleFunc("/api/search", s.HandleLegacySearch)
	mux.HandleFunc("/api/post", s.HandleLegacyPost)
	mux.HandleFunc("/api/streams", s.HandleLegacyStreams)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Global CORS headers
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
