package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

)

// HandleLegacyCookie handles GET /api/cookie for worker keepalive
func (s *Server) HandleLegacyCookie(w http.ResponseWriter, r *http.Request) {
	jsonResponse(w, http.StatusOK, map[string]any{
		"success":          true,
		"cookie_present":   true,
		"cookie_timestamp": time.Now().Unix(),
	})
}

// HandleLegacySearch handles GET /api/search?q={query}&ott={ott} matching HRSL worker contract
func (s *Server) HandleLegacySearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		jsonResponse(w, http.StatusOK, map[string]any{"results": []any{}})
		return
	}

	ott := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("ott")))
	if ott == "" {
		ott = "nf"
	}

	p, ok := s.providers[ott]
	if !ok {
		p = s.providers["nf"]
	}

	cacheKey := fmt.Sprintf("legacy:search:%s:%s", ott, query)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	items, err := p.Search(r.Context(), query)
	if err != nil {
		jsonResponse(w, http.StatusOK, map[string]any{"results": []any{}})
		return
	}

	type legacyItem struct {
		ID string `json:"id"`
		T  string `json:"t"`
	}
	results := make([]legacyItem, 0, len(items))
	for _, it := range items {
		results = append(results, legacyItem{
			ID: it.ID,
			T:  it.Title,
		})
	}

	resp := map[string]any{
		"results": results,
	}
	s.setCache(cacheKey, resp, 30*time.Minute)
	jsonResponse(w, http.StatusOK, resp)
}

// HandleLegacyPost handles GET /api/post?id={id}&ott={ott} matching HRSL worker contract
func (s *Server) HandleLegacyPost(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'id' query parameter")
		return
	}

	ott := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("ott")))
	if ott == "" {
		ott = "nf"
	}

	p, ok := s.providers[ott]
	if !ok {
		p = s.providers["nf"]
	}

	cacheKey := fmt.Sprintf("legacy:post:%s:%s", ott, id)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	details, err := p.GetDetails(r.Context(), id)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	type legacyEpisode struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		T     string `json:"t"`
		Ep    string `json:"ep"`
		S     string `json:"s"`
	}
	var episodes []legacyEpisode
	for _, ep := range details.Episodes {
		episodes = append(episodes, legacyEpisode{
			ID:    ep.ID,
			Title: ep.Title,
			T:     ep.Title,
			Ep:    fmt.Sprintf("E%d", ep.Episode),
			S:     fmt.Sprintf("S%d", ep.Season),
		})
	}

	resp := map[string]any{
		"data": map[string]any{
			"id":       details.ID,
			"title":    details.Title,
			"desc":     details.Plot,
			"year":     details.Year,
			"episodes": episodes,
		},
	}

	s.setCache(cacheKey, resp, 1*time.Hour)
	jsonResponse(w, http.StatusOK, resp)
}

// HandleLegacyStreams handles GET /api/streams?id={id}&title={title}&ott={ott}
func (s *Server) HandleLegacyStreams(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	if id == "" {
		errorResponse(w, http.StatusBadRequest, "missing 'id' query parameter")
		return
	}
	if title == "" {
		title = "Media"
	}

	ott := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("ott")))
	if ott == "" {
		ott = "nf"
	}

	p, ok := s.providers[ott]
	if !ok {
		p = s.providers["nf"]
	}

	cacheKey := fmt.Sprintf("legacy:streams:%s:%s:%s", ott, id, title)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	res, err := p.Resolve(r.Context(), id, title)
	if err != nil {
		errorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}

	type legacySource struct {
		File  string `json:"file"`
		Label string `json:"label"`
		Type  string `json:"type"`
	}
	type legacyTrack struct {
		File  string `json:"file"`
		Label string `json:"label"`
		Kind  string `json:"kind"`
	}

	var sources []legacySource
	for _, s := range res.Sources {
		sources = append(sources, legacySource{
			File:  s.URL,
			Label: s.Quality,
			Type:  s.Type,
		})
	}

	var tracks []legacyTrack
	for _, sub := range res.Subtitles {
		tracks = append(tracks, legacyTrack{
			File:  sub.URL,
			Label: sub.Language,
			Kind:  "captions",
		})
	}

	resp := map[string]any{
		"data": map[string]any{
			"sources": sources,
			"tracks":  tracks,
		},
		"sources": sources,
		"tracks":  tracks,
	}

	s.setCache(cacheKey, resp, 2*time.Hour)
	jsonResponse(w, http.StatusOK, resp)
}
