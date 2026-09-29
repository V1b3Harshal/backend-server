package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cncverse-service/internal/provider"
)

type StremioManifest struct {
	ID          string           `json:"id"`
	Version     string           `json:"version"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Resources   []string         `json:"resources"`
	Types       []string         `json:"types"`
	Catalogs    []StremioCatalog `json:"catalogs"`
	IDPrefixes  []string         `json:"idPrefixes"`
}

type StremioCatalog struct {
	Type           string   `json:"type"`
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	ExtraSupported []string `json:"extraSupported,omitempty"`
}

type StremioStream struct {
	Name          string            `json:"name"`
	Title         string            `json:"title"`
	URL           string            `json:"url"`
	BehaviorHints map[string]any    `json:"behaviorHints,omitempty"`
	Subtitles     []StremioSubtitle `json:"subtitles,omitempty"`
}

type StremioStreamsResponse struct {
	Streams []StremioStream `json:"streams"`
}

type StremioMeta struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Poster      string `json:"poster,omitempty"`
	Description string `json:"description,omitempty"`
	Year        string `json:"year,omitempty"`
}

type StremioCatalogResponse struct {
	Metas []StremioMeta `json:"metas"`
}

type StremioSubtitle struct {
	ID   string `json:"id"`
	Lang string `json:"lang"`
	URL  string `json:"url"`
}

type StremioSubtitlesResponse struct {
	Subtitles []StremioSubtitle `json:"subtitles"`
}

// HandleStremioManifest serves standard Stremio Addon Protocol v3 manifest
func (s *Server) HandleStremioManifest(w http.ResponseWriter, r *http.Request) {
	manifest := StremioManifest{
		ID:          "xyz.hprime.stream",
		Version:     "2.0.0",
		Name:        "HPrime Stream Hub",
		Description: "Ultra-fast global streaming with Bunny CDN edge acceleration and Cinemeta IMDb integration.",
		Resources:   []string{"catalog", "meta", "stream", "subtitles"},
		Types:       []string{"movie", "series"},
		Catalogs: []StremioCatalog{
			{
				Type:           "movie",
				ID:             "top",
				Name:           "Popular Movies",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
			{
				Type:           "series",
				ID:             "top",
				Name:           "Popular Series",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
			{
				Type:           "movie",
				ID:             "year",
				Name:           "New Movies",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
			{
				Type:           "series",
				ID:             "year",
				Name:           "New Series",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
			{
				Type:           "movie",
				ID:             "imdbRating",
				Name:           "Top Rated Movies",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
			{
				Type:           "series",
				ID:             "imdbRating",
				Name:           "Top Rated Series",
				ExtraSupported: []string{"search", "genre", "skip"},
			},
		},
		IDPrefixes: []string{"tt", "cnc_"},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(manifest)
}

// HandleStremioCatalog handles GET /catalog/{type}/{id}.json and extra parameters
func (s *Server) HandleStremioCatalog(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/catalog/")
	path = strings.TrimSuffix(path, ".json")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		jsonResponse(w, http.StatusOK, StremioCatalogResponse{Metas: []StremioMeta{}})
		return
	}

	mtype := parts[0]
	catalogID := parts[1]
	extra := ""
	if len(parts) > 2 {
		extra = strings.Join(parts[2:], "/")
	}

	cacheKey := fmt.Sprintf("stremio:cat:%s:%s:%s", mtype, catalogID, extra)
	if cached, ok := s.getCache(cacheKey); ok {
		jsonResponse(w, http.StatusOK, cached)
		return
	}

	// Map catalogID to Cinemeta standard catalogs
	cinemetaCatID := "top"
	if catalogID == "year" || catalogID == "imdbRating" || catalogID == "top" {
		cinemetaCatID = catalogID
	}

	var cinemetaURL string
	if extra != "" {
		cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/%s/%s.json", mtype, cinemetaCatID, extra)
	} else {
		cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/%s.json", mtype, cinemetaCatID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", cinemetaURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			var catResp StremioCatalogResponse
			if err := json.NewDecoder(resp.Body).Decode(&catResp); err == nil && len(catResp.Metas) > 0 {
				s.setCache(cacheKey, catResp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, catResp)
				return
			}
		}
	}

	// Fallback to provider feed if Cinemeta is unreachable
	p := s.providers["nf"]
	if p == nil {
		jsonResponse(w, http.StatusOK, StremioCatalogResponse{Metas: []StremioMeta{}})
		return
	}
	feed, err := p.GetFeed(ctx)
	if err != nil || feed == nil {
		jsonResponse(w, http.StatusOK, StremioCatalogResponse{Metas: []StremioMeta{}})
		return
	}

	var metas []StremioMeta
	for _, sec := range feed.Sections {
		for _, item := range sec.Items {
			metas = append(metas, StremioMeta{
				ID:     fmt.Sprintf("cnc_%s", item.ID),
				Type:   mtype,
				Name:   item.Title,
				Poster: item.PosterURL,
			})
			if len(metas) >= 30 {
				break
			}
		}
		if len(metas) >= 30 {
			break
		}
	}

	resp := StremioCatalogResponse{Metas: metas}
	s.setCache(cacheKey, resp, 1*time.Hour)
	jsonResponse(w, http.StatusOK, resp)
}

// HandleStremioMeta handles GET /meta/{type}/{id}.json
func (s *Server) HandleStremioMeta(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/meta/")
	path = strings.TrimSuffix(path, ".json")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		http.Error(w, "invalid meta request", http.StatusBadRequest)
		return
	}

	mtype := parts[0]
	id := parts[1]

	cacheKey := fmt.Sprintf("stremio:meta:%s:%s", mtype, id)
	if cached, ok := s.getCache(cacheKey); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cached.([]byte))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	if strings.HasPrefix(id, "tt") {
		cinemetaURL := fmt.Sprintf("https://v3-cinemeta.strem.io/meta/%s/%s.json", mtype, id)
		req, err := http.NewRequestWithContext(ctx, "GET", cinemetaURL, nil)
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err == nil && resp.StatusCode == http.StatusOK {
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				if err == nil && len(body) > 0 {
					s.setCache(cacheKey, body, 6*time.Hour)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Access-Control-Allow-Origin", "*")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(body)
					return
				}
			}
		}
	}

	fallback := map[string]any{
		"meta": map[string]any{
			"id":         id,
			"type":       mtype,
			"name":       id,
			"poster":     fmt.Sprintf("https://images.metahub.space/poster/medium/%s/img", id),
			"background": fmt.Sprintf("https://images.metahub.space/background/medium/%s/img", id),
		},
	}
	jsonResponse(w, http.StatusOK, fallback)
}

// HandleStremioStream handles GET /stream/{type}/{id}.json
// Supports both IMDb IDs (tt...) and direct CNC IDs (cnc_...)
func (s *Server) HandleStremioStream(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/stream/")
	path = strings.TrimSuffix(path, ".json")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: []StremioStream{}})
		return
	}

	mtype := parts[0]
	rawID := parts[1]

	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	host := r.Host
	if xfh := r.Header.Get("X-Forwarded-Host"); xfh != "" {
		host = xfh
	}
	selfBase := fmt.Sprintf("%s://%s", scheme, host)

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	var streams []StremioStream

	// Case 1: Direct CNC ID (e.g. cnc_82023350, 82023350, 0IH8..., or cnc_0RZB1U1IL8TB1J9Z2UN3UF7H2C:1:1)
	if !strings.HasPrefix(rawID, "tt") {
		cleanID := strings.TrimPrefix(rawID, "cnc_")
		season := 0
		episode := 0
		if strings.Contains(cleanID, ":") {
			parts := strings.Split(cleanID, ":")
			cleanID = parts[0]
			if len(parts) >= 3 {
				season, _ = strconv.Atoi(parts[1])
				episode, _ = strconv.Atoi(parts[2])
			}
		}

		defaultProv := "desktop_nf"
		if strings.HasPrefix(cleanID, "pv_") {
			cleanID = strings.TrimPrefix(cleanID, "pv_")
			defaultProv = "desktop_pv"
		} else if strings.HasPrefix(cleanID, "hs_") {
			cleanID = strings.TrimPrefix(cleanID, "hs_")
			defaultProv = "desktop_hs"
		} else if strings.HasPrefix(cleanID, "dp_") {
			cleanID = strings.TrimPrefix(cleanID, "dp_")
			defaultProv = "desktop_dp"
		} else {
			isNumeric := true
			for _, ch := range cleanID {
				if ch < '0' || ch > '9' {
					isNumeric = false
					break
				}
			}
			if !isNumeric {
				defaultProv = "desktop_pv"
			}
		}

		targetID := cleanID
		targetTitle := "Stream"
		if season > 0 && episode > 0 {
			for _, provKey := range []string{defaultProv, "desktop_pv", "desktop_nf", "desktop_hs", "desktop_dp"} {
				prov := s.providers[provKey]
				if prov == nil {
					continue
				}
				details, err := prov.GetDetails(ctx, cleanID)
				if err == nil && details != nil && len(details.Episodes) > 0 {
					for _, ep := range details.Episodes {
						if ep.Season == season && ep.Episode == episode {
							targetID = ep.ID
							defaultProv = provKey
							targetTitle = fmt.Sprintf("%s S%dE%d", details.Title, season, episode)
							break
						}
					}
					if targetID != cleanID {
						break
					}
				}
			}
		} else {
			// Movie: verify which provider actually hosts this movie ID
			for _, provKey := range []string{defaultProv, "desktop_hs", "desktop_dp", "desktop_pv", "desktop_nf"} {
				prov := s.providers[provKey]
				if prov == nil {
					continue
				}
				details, err := prov.GetDetails(ctx, cleanID)
				if err == nil && details != nil && details.Title != "" && details.Title != cleanID {
					defaultProv = provKey
					targetTitle = details.Title
					break
				}
			}
		}

		streams = s.buildStremioStreamsForID(ctx, selfBase, targetID, targetTitle, defaultProv)
		jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: streams})
		return
	}

	// Case 2: IMDb ID (e.g. tt1375666 or tt5753856:1:1)
	if strings.HasPrefix(rawID, "tt") {
		imdbID := rawID
		season := 1
		episode := 1

		if strings.Contains(rawID, ":") {
			idParts := strings.Split(rawID, ":")
			imdbID = idParts[0]
			if len(idParts) >= 3 {
				if sNum, err := strconv.Atoi(idParts[1]); err == nil {
					season = sNum
				}
				if eNum, err := strconv.Atoi(idParts[2]); err == nil {
					episode = eNum
				}
			}
		}

		titleName := resolveImdbTitle(ctx, imdbID, mtype == "series")
		if titleName == "" {
			jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: []StremioStream{}})
			return
		}

		// Search upstream for matching title across providers
		for _, provKey := range []string{"desktop_nf", "desktop_pv", "desktop_hs", "desktop_dp"} {
			prov := s.providers[provKey]
			if prov == nil {
				continue
			}
			items, err := prov.Search(ctx, titleName)
			if err != nil || len(items) == 0 {
				continue
			}

			if mtype == "movie" {
				for _, item := range items {
					strms := s.buildStremioStreamsForID(ctx, selfBase, item.ID, item.Title, provKey)
					if len(strms) > 0 {
						streams = append(streams, strms...)
						break
					}
				}
				if len(streams) > 0 {
					break
				}
			} else {
				// Series: check search result items for the requested season/episode
				found := false
				for _, item := range items {
					details, err := prov.GetDetails(ctx, item.ID)
					if err != nil || details == nil {
						continue
					}
					for _, ep := range details.Episodes {
						if ep.Season == season && ep.Episode == episode {
							epTitle := fmt.Sprintf("%s - S%dE%d", titleName, season, episode)
							strms := s.buildStremioStreamsForID(ctx, selfBase, ep.ID, epTitle, provKey)
							if len(strms) > 0 {
								streams = append(streams, strms...)
								found = true
								break
							}
						}
					}
					if found {
						break
					}
				}
				if found {
					break
				}
			}
		}
		jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: streams})
		return
	}
}

// buildStremioStreamsForID constructs stream entries pointing to backend HLS relay
func (s *Server) buildStremioStreamsForID(ctx context.Context, selfBase, id, title, provider string) []StremioStream {
	var streams []StremioStream

	streamBase := "https://backend.hprime.xyz"
	if strings.Contains(selfBase, "localhost") || strings.Contains(selfBase, "127.0.0.1") {
		streamBase = selfBase
	}

	desktopProv := provider
	if !strings.HasPrefix(desktopProv, "desktop_") {
		desktopProv = "desktop_" + desktopProv
	}
	mobProv := strings.TrimPrefix(provider, "desktop_")

	// Collect subtitles (NetMirror upstream VTT)
	var subs []StremioSubtitle
	subs = append(subs, StremioSubtitle{
		ID:   "upstream_eng",
		Lang: "English",
		URL:  fmt.Sprintf("https://s35.freecdn34.top/subs/%s/eng.vtt", id),
	})

	// 1. CNCVerse Desktop Streams (NewTV Direct Relay - Full Multi-Audio & Subtitles)
	for _, q := range []string{"1080p", "720p", "480p"} {
		urlQ := fmt.Sprintf("%s/v1/hls/playlist.m3u8?id=%s&provider=%s&q=%s",
			streamBase, url.QueryEscape(id), url.QueryEscape(desktopProv), url.QueryEscape(q))

		desc := "Full HD • Multi-Audio & Subtitles"
		if q == "720p" {
			desc = "HD • Fast Buffer"
		} else if q == "480p" {
			desc = "SD • Data Saver"
		}

		streams = append(streams, StremioStream{
			Name:  fmt.Sprintf("CNCVerse Desktop [%s]", q),
			Title: fmt.Sprintf("⚡ %s • NewTV Direct Relay\n%s • %s", q, title, desc),
			URL:   urlQ,
			BehaviorHints: map[string]any{
				"notWebReady": false,
			},
			Subtitles: subs,
		})
	}

	// 2. CNCVerse Mobile Streams (Mobile Direct Relay - High Speed Stream)
	for _, q := range []string{"1080p", "720p", "480p"} {
		urlQ := fmt.Sprintf("%s/v1/hls/playlist.m3u8?id=%s&provider=%s&q=%s",
			streamBase, url.QueryEscape(id), url.QueryEscape(mobProv), url.QueryEscape(q))

		desc := "Full HD • Multi-Audio & Subtitles"
		if q == "720p" {
			desc = "HD • Fast Buffer"
		} else if q == "480p" {
			desc = "SD • Data Saver"
		}

		streams = append(streams, StremioStream{
			Name:  fmt.Sprintf("CNCVerse Mobile [%s]", q),
			Title: fmt.Sprintf("📱 %s • Mobile Direct Relay\n%s • %s", q, title, desc),
			URL:   urlQ,
			BehaviorHints: map[string]any{
				"notWebReady": false,
			},
			Subtitles: subs,
		})
	}

	return streams
}

// HandleStremioSubtitles handles GET /subtitles/{type}/{id}.json
func (s *Server) HandleStremioSubtitles(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/subtitles/")
	path = strings.TrimSuffix(path, ".json")
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		jsonResponse(w, http.StatusOK, StremioSubtitlesResponse{Subtitles: []StremioSubtitle{}})
		return
	}

	mtype := parts[0]
	rawID := parts[1]
	cleanID := strings.TrimPrefix(rawID, "cnc_")

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if strings.HasPrefix(rawID, "tt") {
		imdbID := rawID
		season := 1
		episode := 1
		if strings.Contains(rawID, ":") {
			idParts := strings.Split(rawID, ":")
			imdbID = idParts[0]
			if len(idParts) >= 3 {
				if sNum, err := strconv.Atoi(idParts[1]); err == nil {
					season = sNum
				}
				if eNum, err := strconv.Atoi(idParts[2]); err == nil {
					episode = eNum
				}
			}
		}

		titleName := resolveImdbTitle(ctx, imdbID, mtype == "series")
		if titleName != "" {
			for _, provKey := range []string{"desktop_nf", "desktop_pv", "desktop_hs", "desktop_dp"} {
				prov := s.providers[provKey]
				if prov == nil {
					continue
				}
				items, err := prov.Search(ctx, titleName)
				if err != nil || len(items) == 0 {
					continue
				}
				if mtype == "movie" {
					cleanID = items[0].ID
					break
				} else {
					details, err := prov.GetDetails(ctx, items[0].ID)
					if err == nil && details != nil {
						for _, ep := range details.Episodes {
							if ep.Season == season && ep.Episode == episode {
								cleanID = ep.ID
								break
							}
						}
						if cleanID != "" && cleanID != rawID {
							break
						}
					}
				}
			}
		}
	} else if strings.Contains(cleanID, ":") {
		cParts := strings.Split(cleanID, ":")
		seriesID := cParts[0]
		season := 1
		episode := 1
		if len(cParts) >= 3 {
			if s, err := strconv.Atoi(cParts[1]); err == nil {
				season = s
			}
			if e, err := strconv.Atoi(cParts[2]); err == nil {
				episode = e
			}
		}
		cleanID = seriesID
		for _, provKey := range []string{"desktop_pv", "desktop_nf", "desktop_hs", "desktop_dp"} {
			prov := s.providers[provKey]
			if prov == nil {
				continue
			}
			details, err := prov.GetDetails(ctx, seriesID)
			if err == nil && details != nil {
				for _, ep := range details.Episodes {
					if ep.Season == season && ep.Episode == episode {
						cleanID = ep.ID
						break
					}
				}
			}
			if cleanID != seriesID {
				break
			}
		}
	} else {
		if idx := strings.Index(cleanID, ":"); idx != -1 {
			cleanID = cleanID[:idx]
		}
	}

	var subs []StremioSubtitle
	subs = append(subs, StremioSubtitle{
		ID:   "upstream_eng",
		Lang: "English",
		URL:  fmt.Sprintf("https://s35.freecdn34.top/subs/%s/eng.vtt", cleanID),
	})

	for _, p := range []string{"hs", "nf", "pv"} {
		parsedMaster, err := provider.FetchGenuineMasterWithRetry(ctx, s.sessionMgr, s.resolver, s.mainURL, p, cleanID)
		if err == nil && parsedMaster != nil && len(parsedMaster.Subtitles) > 0 {
			for idx, sub := range parsedMaster.Subtitles {
				vttURL := sub.URL
				if strings.HasSuffix(vttURL, ".m3u8") {
					vttURL = strings.TrimSuffix(vttURL, ".m3u8") + ".vtt"
				}
				subs = append(subs, StremioSubtitle{
					ID:   fmt.Sprintf("sub_%s_%d", p, idx+1),
					Lang: sub.Language,
					URL:  vttURL,
				})
			}
			break
		}
	}

	jsonResponse(w, http.StatusOK, StremioSubtitlesResponse{Subtitles: subs})
}

func resolveImdbTitle(ctx context.Context, imdbID string, isSeries bool) string {
	client := &http.Client{Timeout: 8 * time.Second}
	mtype := "movie"
	if isSeries {
		mtype = "series"
	}
	url := fmt.Sprintf("https://v3-cinemeta.strem.io/meta/%s/%s.json", mtype, imdbID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}

	var data struct {
		Meta struct {
			Name string `json:"name"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &data); err == nil {
		return data.Meta.Name
	}
	return ""
}
