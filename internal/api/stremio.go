package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"cncverse-service/internal/core"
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

type StremioExtraProperty struct {
	Name       string   `json:"name"`
	IsRequired bool     `json:"isRequired,omitempty"`
	Options    []string `json:"options,omitempty"`
}

type StremioCatalog struct {
	Type           string                 `json:"type"`
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	Extra          []StremioExtraProperty `json:"extra,omitempty"`
	ExtraSupported []string               `json:"extraSupported,omitempty"`
	Genres         []string               `json:"genres,omitempty"`
}

type StremioStream struct {
	Name          string            `json:"name"`
	Title         string            `json:"title"`
	URL           string            `json:"url"`
	SourceName    string            `json:"sourceName,omitempty"`
	Group         string            `json:"group,omitempty"`
	BehaviorHints map[string]any    `json:"behaviorHints,omitempty"`
	Subtitles     []StremioSubtitle `json:"subtitles,omitempty"`
}

type StremioStreamsResponse struct {
	Streams []StremioStream `json:"streams"`
}

type StremioMeta struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Poster      string   `json:"poster,omitempty"`
	Background  string   `json:"background,omitempty"`
	Description string   `json:"description,omitempty"`
	Year        string   `json:"year,omitempty"`
	ReleaseInfo string   `json:"releaseInfo,omitempty"`
	IMDbRating  string   `json:"imdbRating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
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
		Version:     "2.2.0",
		Name:        "HPrime Stream Hub",
		Description: "Ultra-fast global streaming with Bunny CDN edge acceleration, Cinemeta IMDb integration, and curated provider catalogs.",
		Resources:   []string{"catalog", "meta", "stream", "subtitles"},
		Types:       []string{"movie", "series"},
		Catalogs: []StremioCatalog{
			// 1. Cinemeta Global Discoveries (infinite scroll + genres)
			{
				Type:           "movie",
				ID:             "top",
				Name:           "Popular Movies",
				Extra:          []StremioExtraProperty{{Name: "search"}, {Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"search", "genre", "skip"},
				Genres:         []string{"Action", "Adventure", "Animation", "Comedy", "Crime", "Documentary", "Drama", "Family", "Fantasy", "History", "Horror", "Music", "Mystery", "Romance", "Sci-Fi", "Thriller", "War", "Western"},
			},
			{
				Type:           "series",
				ID:             "top",
				Name:           "Popular Series",
				Extra:          []StremioExtraProperty{{Name: "search"}, {Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"search", "genre", "skip"},
				Genres:         []string{"Action & Adventure", "Animation", "Comedy", "Crime", "Documentary", "Drama", "Family", "Kids", "Mystery", "Reality", "Sci-Fi & Fantasy", "War & Politics", "Western"},
			},
			{
				Type:           "movie",
				ID:             "year",
				Name:           "New Movies",
				Extra:          []StremioExtraProperty{{Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"genre", "skip"},
			},
			{
				Type:           "series",
				ID:             "year",
				Name:           "New Series",
				Extra:          []StremioExtraProperty{{Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"genre", "skip"},
			},
			{
				Type:           "movie",
				ID:             "imdbRating",
				Name:           "Top Rated Movies",
				Extra:          []StremioExtraProperty{{Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"genre", "skip"},
			},
			{
				Type:           "series",
				ID:             "imdbRating",
				Name:           "Top Rated Series",
				Extra:          []StremioExtraProperty{{Name: "genre"}, {Name: "skip"}},
				ExtraSupported: []string{"genre", "skip"},
			},

			// 2. Direct Mirror Streaming Hubs
			{
				Type:           "movie",
				ID:             "netflix",
				Name:           "Netflix Movies",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "netflix",
				Name:           "Netflix Series",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "movie",
				ID:             "prime",
				Name:           "Prime Video Movies",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "prime",
				Name:           "Prime Video Series",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "movie",
				ID:             "hotstar",
				Name:           "Hotstar & Disney Movies",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "hotstar",
				Name:           "Hotstar & Disney Series",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},

			// 3. High-Demand Curated Categories
			{
				Type:           "movie",
				ID:             "bollywood",
				Name:           "Bollywood & Hindi Cinema",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "bollywood",
				Name:           "Indian & Desi Series",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "korean",
				Name:           "K-Drama & Asian Wave",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "movie",
				ID:             "korean",
				Name:           "Korean & Asian Movies",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "movie",
				ID:             "action",
				Name:           "Action & Sci-Fi Universe",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "anime",
				Name:           "Anime & Animation",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "mx_shows",
				Name:           "MX Originals & Web Series",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "series",
				ID:             "mx_thrillers",
				Name:           "MX Crime Thrillers",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
			},
			{
				Type:           "movie",
				ID:             "mx_movies",
				Name:           "MX Bollywood Hits",
				Extra:          []StremioExtraProperty{{Name: "skip"}},
				ExtraSupported: []string{"skip"},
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

	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()

	// 1. Handle provider-specific catalogs (netflix, prime, hotstar, mxplayer, mx_shows, mx_thrillers, mx_movies)
	provKey := ""
	switch catalogID {
	case "netflix", "nf":
		provKey = "desktop_nf"
	case "prime", "pv":
		provKey = "desktop_pv"
	case "hotstar", "hs":
		provKey = "desktop_hs"
	case "mxplayer", "mx", "mx_shows", "mx_thrillers", "mx_movies":
		provKey = "desktop_mx"
	}

	searchQuery := ""
	if extra != "" {
		for _, part := range strings.Split(extra, "&") {
			if strings.HasPrefix(part, "search=") {
				searchQuery = strings.TrimPrefix(part, "search=")
				if unescaped, err := url.QueryUnescape(searchQuery); err == nil {
					searchQuery = unescaped
				}
				searchQuery = strings.TrimSpace(searchQuery)
			}
		}
	}

	if provKey != "" {
		p := s.providers[provKey]
		if p == nil {
			if strings.HasPrefix(provKey, "desktop_") {
				p = s.providers[strings.TrimPrefix(provKey, "desktop_")]
			}
			if p == nil {
				p = s.providers["nf"]
			}
		}
		if p != nil {
			var metas []StremioMeta
			seen := make(map[string]bool)
			isMovieCat := (mtype == "movie")

			type candidateItem struct {
				id        string
				secTitle  string
				posterURL string
				title     string
			}
			var candidates []candidateItem

			if searchQuery != "" {
				sItems, err := p.Search(ctx, searchQuery)
				if err == nil {
					for _, item := range sItems {
						if seen[item.ID] {
							continue
						}
						seen[item.ID] = true
						candidates = append(candidates, candidateItem{
							id:        item.ID,
							secTitle:  "Search",
							posterURL: item.PosterURL,
							title:     item.Title,
						})
						if len(candidates) >= 30 {
							break
						}
					}
				}
			} else {
				// For MXPlayer sub-shelves, use BrowseShelf if available
				var shelfItems []core.SearchItem
				if mxProv, ok := p.(*provider.MXPlayerProvider); ok && (catalogID == "mx_shows" || catalogID == "mx_thrillers" || catalogID == "mx_movies") {
					shelfItems, _ = mxProv.BrowseShelf(ctx, catalogID)
				}

				if len(shelfItems) > 0 {
					for _, item := range shelfItems {
						if seen[item.ID] {
							continue
						}
						seen[item.ID] = true
						candidates = append(candidates, candidateItem{
							id:        item.ID,
							secTitle:  "MXPlayer",
							posterURL: item.PosterURL,
							title:     item.Title,
						})
						if len(candidates) >= 30 {
							break
						}
					}
				} else {
					feed, err := p.GetFeed(ctx)
					if err == nil && feed != nil {
						for _, sec := range feed.Sections {
							secTitle := strings.ToLower(sec.Title)
							isSeriesSec := strings.Contains(secTitle, "tv") || strings.Contains(secTitle, "series") || strings.Contains(secTitle, "shows") || strings.Contains(secTitle, "specials")
							isMovieSec := strings.Contains(secTitle, "movie") || strings.Contains(secTitle, "film")

							if isMovieCat && isSeriesSec && !isMovieSec {
								continue
							}
							if !isMovieCat && isMovieSec && !isSeriesSec {
								continue
							}

							for _, item := range sec.Items {
								if seen[item.ID] {
									continue
								}
								seen[item.ID] = true
								candidates = append(candidates, candidateItem{
									id:        item.ID,
									secTitle:  sec.Title,
									posterURL: item.PosterURL,
									title:     item.Title,
								})
								if len(candidates) >= 30 {
									break
								}
							}
							if len(candidates) >= 30 {
								break
							}
						}
					}
				}
			}

				// Concurrently resolve real item titles & details
				type resolvedMeta struct {
					meta  StremioMeta
					valid bool
				}
				resolved := make([]resolvedMeta, len(candidates))
				var wg sync.WaitGroup
				sem := make(chan struct{}, 8)

				for i, c := range candidates {
					wg.Add(1)
					go func(idx int, cand candidateItem) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()

						cleanTitle := cand.title
						desc := ""
						isSeries := false

						cacheKey := fmt.Sprintf("stremio:cand_details:%s", cand.id)
						if cached, ok := s.getCache(cacheKey); ok {
							if d, ok := cached.(*core.MediaDetails); ok && d != nil {
								cleanTitle = d.Title
								desc = d.Plot
								isSeries = len(d.Episodes) > 0
							}
						} else {
							detailCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
							d, err := p.GetDetails(detailCtx, cand.id)
							cancel()
							if err == nil && d != nil && d.Title != "" && d.Title != cand.id {
								cleanTitle = d.Title
								desc = d.Plot
								isSeries = len(d.Episodes) > 0
								s.setCache(cacheKey, d, 24*time.Hour)
							}
						}

						// If item comes from series feed/category or title implies shows, treat as series
						if !isSeries && (strings.Contains(strings.ToLower(cand.secTitle), "show") ||
							strings.Contains(strings.ToLower(cand.secTitle), "series") ||
							strings.Contains(strings.ToLower(cand.secTitle), "tv") ||
							mtype == "series") {
							isSeries = true
						}

						// Discard series from movie catalog and movies from series catalog
						if isMovieCat && isSeries {
							return
						}
						if !isMovieCat && !isSeries && desc != "" {
							return
						}

						if cleanTitle == "" || cleanTitle == cand.id {
							cleanTitle = cand.secTitle
						}
						if desc == "" {
							desc = fmt.Sprintf("%s (%s)", cleanTitle, cand.secTitle)
						}

						resolved[idx] = resolvedMeta{
							valid: true,
							meta: StremioMeta{
								ID:          fmt.Sprintf("cnc_%s", cand.id),
								Type:        mtype,
								Name:        cleanTitle,
								Poster:      cand.posterURL,
								Description: desc,
							},
						}
					}(i, c)
				}
				wg.Wait()

				for _, r := range resolved {
					if r.valid && r.meta.Name != "" {
						metas = append(metas, r.meta)
						if len(metas) >= 25 {
							break
						}
					}
				}

				resp := StremioCatalogResponse{Metas: metas}
				s.setCache(cacheKey, resp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, resp)
				return
			}
		}

	// 2. Curated Genre & Regional Hubs (bollywood, korean, anime, action)
	switch catalogID {
	case "bollywood":
		if s.tmdb != nil && s.tmdb.HasKey() {
			metas, err := s.tmdb.Discover(ctx, mtype, "with_original_language=hi&sort_by=popularity.desc", 1)
			if err == nil && len(metas) > 0 {
				var resMetas []StremioMeta
				for _, m := range metas {
					resMetas = append(resMetas, mapToStremioMeta(m))
				}
				resp := StremioCatalogResponse{Metas: resMetas}
				s.setCache(cacheKey, resp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, resp)
				return
			}
		}
		bMetas := s.getCuratedBollywoodMetas(mtype)
		if len(bMetas) > 0 {
			resp := StremioCatalogResponse{Metas: bMetas}
			s.setCache(cacheKey, resp, 2*time.Hour)
			jsonResponse(w, http.StatusOK, resp)
			return
		}

	case "korean":
		if s.tmdb != nil && s.tmdb.HasKey() {
			metas, err := s.tmdb.Discover(ctx, mtype, "with_original_language=ko&sort_by=popularity.desc", 1)
			if err == nil && len(metas) > 0 {
				var resMetas []StremioMeta
				for _, m := range metas {
					resMetas = append(resMetas, mapToStremioMeta(m))
				}
				resp := StremioCatalogResponse{Metas: resMetas}
				s.setCache(cacheKey, resp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, resp)
				return
			}
		}
		kMetas := s.getCuratedKoreanMetas(mtype)
		if len(kMetas) > 0 {
			resp := StremioCatalogResponse{Metas: kMetas}
			s.setCache(cacheKey, resp, 2*time.Hour)
			jsonResponse(w, http.StatusOK, resp)
			return
		}

	case "anime":
		if s.tmdb != nil && s.tmdb.HasKey() {
			metas, err := s.tmdb.Discover(ctx, mtype, "with_genres=16&with_original_language=ja&sort_by=popularity.desc", 1)
			if err == nil && len(metas) > 0 {
				var resMetas []StremioMeta
				for _, m := range metas {
					resMetas = append(resMetas, mapToStremioMeta(m))
				}
				resp := StremioCatalogResponse{Metas: resMetas}
				s.setCache(cacheKey, resp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, resp)
				return
			}
		}
		var animeMetas []StremioMeta
		if mtype == "movie" {
			animeMetas = []StremioMeta{
				{ID: "tt11032374", Type: "movie", Name: "Demon Slayer - Mugen Train", Poster: "https://images.metahub.space/poster/medium/tt11032374/img", ReleaseInfo: "2020", IMDbRating: "8.2", Genres: []string{"Anime", "Action"}},
				{ID: "tt5323662", Type: "movie", Name: "Your Name.", Poster: "https://images.metahub.space/poster/medium/tt5323662/img", ReleaseInfo: "2016", IMDbRating: "8.4", Genres: []string{"Anime", "Romance"}},
				{ID: "tt0245429", Type: "movie", Name: "Spirited Away", Poster: "https://images.metahub.space/poster/medium/tt0245429/img", ReleaseInfo: "2001", IMDbRating: "8.6", Genres: []string{"Anime", "Fantasy"}},
				{ID: "tt15440620", Type: "movie", Name: "Suzume", Poster: "https://images.metahub.space/poster/medium/tt15440620/img", ReleaseInfo: "2022", IMDbRating: "7.7", Genres: []string{"Anime", "Adventure"}},
				{ID: "tt14331144", Type: "movie", Name: "Jujutsu Kaisen 0", Poster: "https://images.metahub.space/poster/medium/tt14331144/img", ReleaseInfo: "2021", IMDbRating: "7.8", Genres: []string{"Anime", "Action"}},
				{ID: "tt5311514", Type: "movie", Name: "A Silent Voice", Poster: "https://images.metahub.space/poster/medium/tt5311514/img", ReleaseInfo: "2016", IMDbRating: "8.1", Genres: []string{"Anime", "Drama"}},
				{ID: "tt0347149", Type: "movie", Name: "Howl's Moving Castle", Poster: "https://images.metahub.space/poster/medium/tt0347149/img", ReleaseInfo: "2004", IMDbRating: "8.2", Genres: []string{"Anime", "Fantasy"}},
			}
		} else {
			animeMetas = []StremioMeta{
				{ID: "tt21209876", Type: "series", Name: "Solo Leveling", Poster: "https://images.metahub.space/poster/medium/tt21209876/img", ReleaseInfo: "2024", IMDbRating: "8.4", Genres: []string{"Anime", "Action"}},
				{ID: "tt9335498", Type: "series", Name: "Demon Slayer: Kimetsu no Yaiba", Poster: "https://images.metahub.space/poster/medium/tt9335498/img", ReleaseInfo: "2019", IMDbRating: "8.6", Genres: []string{"Anime", "Action"}},
				{ID: "tt2560140", Type: "series", Name: "Attack on Titan", Poster: "https://images.metahub.space/poster/medium/tt2560140/img", ReleaseInfo: "2013", IMDbRating: "9.1", Genres: []string{"Anime", "Action"}},
				{ID: "tt12343534", Type: "series", Name: "Jujutsu Kaisen", Poster: "https://images.metahub.space/poster/medium/tt12343534/img", ReleaseInfo: "2020", IMDbRating: "8.5", Genres: []string{"Anime", "Supernatural"}},
				{ID: "tt13616990", Type: "series", Name: "Chainsaw Man", Poster: "https://images.metahub.space/poster/medium/tt13616990/img", ReleaseInfo: "2022", IMDbRating: "8.4", Genres: []string{"Anime", "Action"}},
				{ID: "tt0877057", Type: "series", Name: "Death Note", Poster: "https://images.metahub.space/poster/medium/tt0877057/img", ReleaseInfo: "2006", IMDbRating: "8.9", Genres: []string{"Anime", "Mystery"}},
				{ID: "tt0388629", Type: "series", Name: "One Piece", Poster: "https://images.metahub.space/poster/medium/tt0388629/img", ReleaseInfo: "1999", IMDbRating: "8.9", Genres: []string{"Anime", "Adventure"}},
				{ID: "tt7441658", Type: "series", Name: "Black Clover", Poster: "https://images.metahub.space/poster/medium/tt7441658/img", ReleaseInfo: "2017", IMDbRating: "8.3", Genres: []string{"Anime", "Fantasy"}},
			}
		}
		catResp := StremioCatalogResponse{Metas: animeMetas}
		s.setCache(cacheKey, catResp, 2*time.Hour)
		jsonResponse(w, http.StatusOK, catResp)
		return

	case "action":
		if s.tmdb != nil && s.tmdb.HasKey() {
			metas, err := s.tmdb.Discover(ctx, mtype, "with_genres=28&sort_by=popularity.desc", 1)
			if err == nil && len(metas) > 0 {
				var resMetas []StremioMeta
				for _, m := range metas {
					resMetas = append(resMetas, mapToStremioMeta(m))
				}
				resp := StremioCatalogResponse{Metas: resMetas}
				s.setCache(cacheKey, resp, 2*time.Hour)
				jsonResponse(w, http.StatusOK, resp)
				return
			}
		}
		cinemetaURL := fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/top/genre=Action.json", mtype)
		if extra != "" {
			cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/top/%s.json", mtype, extra)
		}
		if catResp, ok := fetchCinemetaCatalog(ctx, cinemetaURL); ok {
			s.setCache(cacheKey, catResp, 2*time.Hour)
			jsonResponse(w, http.StatusOK, catResp)
			return
		}
	}

	// 3. Standard Cinemeta catalogs (top, year, imdbRating)
	cinemetaCatID := "top"
	if searchQuery == "" && (catalogID == "year" || catalogID == "imdbRating" || catalogID == "top") {
		cinemetaCatID = catalogID
	}

	var cinemetaURL string
	if searchQuery != "" {
		cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/top/search=%s.json", mtype, url.QueryEscape(searchQuery))
	} else if extra != "" {
		cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/%s/%s.json", mtype, cinemetaCatID, extra)
	} else {
		cinemetaURL = fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/%s.json", mtype, cinemetaCatID)
	}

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

	// 3. Fallback to provider feed if Cinemeta unreachable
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
	seen := make(map[string]bool)
	for _, sec := range feed.Sections {
		for _, item := range sec.Items {
			if seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			metas = append(metas, StremioMeta{
				ID:     fmt.Sprintf("cnc_%s", item.ID),
				Type:   mtype,
				Name:   item.Title,
				Poster: item.PosterURL,
			})
			if len(metas) >= 40 {
				break
			}
		}
		if len(metas) >= 40 {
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

	// If IMDb ID, fetch rich meta
	if strings.HasPrefix(id, "tt") {
		// 1. If TMDB is available, fetch rich metadata (4K backdrop, cast with photos, full season episodes with stills)
		if s.tmdb != nil && s.tmdb.HasKey() {
			tmdbID, metaObj, err := s.tmdb.FindByIMDb(ctx, id, mtype)
			if err == nil && metaObj != nil {
				castNames, fullCast, dirs, writers := s.tmdb.GetCredits(ctx, tmdbID, mtype)
				if len(castNames) > 0 {
					metaObj["cast"] = castNames
				}
				if len(fullCast) > 0 {
					metaObj["credits"] = fullCast
				}
				if len(dirs) > 0 {
					metaObj["director"] = strings.Join(dirs, ", ")
				}
				if len(writers) > 0 {
					metaObj["writer"] = strings.Join(writers, ", ")
				}

				if mtype == "series" || mtype == "tv" {
					videos, sErr := s.tmdb.GetSeasonVideos(ctx, tmdbID, 1, id)
					if sErr == nil && len(videos) > 0 {
						metaObj["videos"] = videos
					}
				}

				respBytes, err := json.Marshal(map[string]any{"meta": metaObj})
				if err == nil {
					s.setCache(cacheKey, respBytes, 6*time.Hour)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Access-Control-Allow-Origin", "*")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(respBytes)
					return
				}
			}
		}

		// 2. Cinemeta fallback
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
	} else {
		// Numeric or CNC ID: query provider details to get real title, plot, episodes
		cleanID := strings.TrimPrefix(id, "cnc_")
		cleanID = strings.TrimPrefix(cleanID, "hs_")
		cleanID = strings.TrimPrefix(cleanID, "pv_")
		cleanID = strings.TrimPrefix(cleanID, "dp_")
		cleanID = strings.TrimPrefix(cleanID, "nf_")
		cleanID = strings.TrimPrefix(cleanID, "mx_")

		var details *core.MediaDetails
		provCandidateKeys := []string{"desktop_hs", "desktop_nf", "desktop_pv", "desktop_dp", "desktop_mx", "hs", "nf", "pv", "mx"}
		for _, provName := range provCandidateKeys {
			if prov := s.providers[provName]; prov != nil {
				d, err := prov.GetDetails(ctx, cleanID)
				if err == nil && d != nil && d.Title != "" && d.Title != cleanID {
					if details == nil || (mtype == "series" && len(d.Episodes) > 0 && len(details.Episodes) == 0) {
						details = d
						if mtype != "series" || len(d.Episodes) > 0 {
							break
						}
					}
				}
			}
		}

		if details != nil {
			resolvedType := mtype
			if len(details.Episodes) > 0 {
				resolvedType = "series"
			} else if mtype == "series" && len(details.Episodes) == 0 {
				resolvedType = "movie"
			}
			poster := fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", cleanID)
			background := fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", cleanID)
			if details.PosterURL != "" {
				poster = details.PosterURL
				background = details.PosterURL
			}
			metaObj := map[string]any{
				"id":          id,
				"type":        resolvedType,
				"name":        details.Title,
				"poster":      poster,
				"background":  background,
				"description": details.Plot,
				"releaseInfo": details.Year,
			}
			if details.Genre != "" {
				metaObj["genres"] = strings.Split(details.Genre, ",")
			}
			if len(details.Episodes) > 0 {
				var videos []map[string]any
				for _, ep := range details.Episodes {
					videoID := fmt.Sprintf("%s:%d:%d", cleanID, ep.Season, ep.Episode)
					if strings.HasPrefix(id, "cnc_") {
						videoID = fmt.Sprintf("cnc_%s:%d:%d", cleanID, ep.Season, ep.Episode)
					}
					videos = append(videos, map[string]any{
						"id":      videoID,
						"title":   ep.Title,
						"season":  ep.Season,
						"episode": ep.Episode,
					})
				}
				metaObj["videos"] = videos
			}

			respBytes, err := json.Marshal(map[string]any{"meta": metaObj})
			if err == nil {
				cacheTTL := 6 * time.Hour
				if mtype == "series" && len(details.Episodes) == 0 {
					cacheTTL = 30 * time.Second
				}
				s.setCache(cacheKey, respBytes, cacheTTL)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(respBytes)
				return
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
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: []StremioStream{}})
		return
	}

	mtype := parts[0]
	rawID := parts[1]
	if unescaped, err := url.PathUnescape(rawID); err == nil {
		rawID = unescaped
	}
	rawID = strings.ReplaceAll(rawID, "%3A", ":")
	rawID = strings.ReplaceAll(rawID, "%3a", ":")

	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	host := r.Host
	if xfh := r.Header.Get("X-Forwarded-Host"); xfh != "" {
		host = xfh
	}
	selfBase := fmt.Sprintf("%s://%s", scheme, host)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
		} else if strings.HasPrefix(cleanID, "mx_") {
			cleanID = strings.TrimPrefix(cleanID, "mx_")
			defaultProv = "desktop_mx"
		} else if len(cleanID) == 32 {
			// 32-char hex hash is characteristic of MXPlayer IDs
			defaultProv = "desktop_mx"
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
			for _, provKey := range []string{defaultProv, "desktop_hs", "desktop_pv", "desktop_nf", "desktop_dp", "hs", "pv", "nf"} {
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
			// Movie or unspecified episode: verify provider and check if it's actually a series
			for _, provKey := range []string{defaultProv, "desktop_hs", "desktop_dp", "desktop_pv", "desktop_nf", "hs", "pv", "nf"} {
				prov := s.providers[provKey]
				if prov == nil {
					continue
				}
				details, err := prov.GetDetails(ctx, cleanID)
				if err == nil && details != nil && details.Title != "" && details.Title != cleanID {
					defaultProv = provKey
					targetTitle = details.Title
					if len(details.Episodes) > 0 {
						// Fallback for series requested without explicit S:E - default to S1E1
						targetID = details.Episodes[0].ID
						targetTitle = fmt.Sprintf("%s S%dE%d", details.Title, details.Episodes[0].Season, details.Episodes[0].Episode)
					}
					break
				}
			}
		}

		streams = s.buildStremioStreamsForID(ctx, selfBase, targetID, targetTitle, defaultProv)
		seenURLs := make(map[string]bool)
		var uniqueStreams []StremioStream
		for _, strm := range streams {
			if strm.URL != "" && !seenURLs[strm.URL] {
				seenURLs[strm.URL] = true
				uniqueStreams = append(uniqueStreams, strm)
			}
		}
		streams = uniqueStreams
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

		targetMeta := resolveImdbTitle(ctx, imdbID, mtype == "series")
		if targetMeta.Title == "" {
			jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: []StremioStream{}})
			return
		}

		// Search upstream for matching title across providers concurrently
		// desktop_mx provides zero-buffering direct CloudFront CDN streams, so we prioritize it alongside desktop_nf
		provKeys := []string{"desktop_mx", "desktop_nf", "desktop_pv", "desktop_hs"}
		type provResult struct {
			provKey string
			streams []StremioStream
		}
		resChan := make(chan provResult, len(provKeys))
		var provWg sync.WaitGroup

		for _, pk := range provKeys {
			prov := s.providers[pk]
			if prov == nil {
				continue
			}
			provWg.Add(1)
			go func(key string, p provider.Provider) {
				defer provWg.Done()
				subCtx, subCancel := context.WithTimeout(ctx, 25*time.Second)
				defer subCancel()

				items, err := p.Search(subCtx, targetMeta.Title)
				if err != nil || len(items) == 0 {
					return
				}

				var provStreams []StremioStream
				if mtype == "movie" {
					for _, item := range items {
						itemYear := extractYear(item.Title)
						if !isStrictTitleMatch(targetMeta.Title, targetMeta.Year, item.Title, itemYear) {
							continue
						}
						strms := s.buildStremioStreamsForID(subCtx, selfBase, item.ID, item.Title, key)
						if len(strms) > 0 {
							provStreams = append(provStreams, strms...)
							break
						}
					}
				} else {
					// Series: check search result items for requested season/episode
					for _, item := range items {
						itemYear := extractYear(item.Title)
						if !isStrictTitleMatch(targetMeta.Title, targetMeta.Year, item.Title, itemYear) {
							continue
						}
						details, err := p.GetDetails(subCtx, item.ID)
						if err != nil || details == nil {
							continue
						}
						if details.Year != "" {
							detYear := extractYear(details.Year)
							if detYear > 0 && targetMeta.Year > 0 && !checkYearCompatibility(targetMeta.Year, detYear) {
								continue
							}
						}
						foundEp := false
						for _, ep := range details.Episodes {
							if ep.Season == season && ep.Episode == episode {
								epTitle := fmt.Sprintf("%s - S%dE%d", targetMeta.Title, season, episode)
								strms := s.buildStremioStreamsForID(subCtx, selfBase, ep.ID, epTitle, key)
								if len(strms) > 0 {
									provStreams = append(provStreams, strms...)
									foundEp = true
									break
								}
							}
						}
						if foundEp {
							break
						}
					}
				}

				if key == "desktop_mx" || key == "mx" {
					fmt.Printf("[Stremio] MXPlayer search for '%s': found %d items, resolved %d streams\n", targetMeta.Title, len(items), len(provStreams))
				}

				if len(provStreams) > 0 {
					resChan <- provResult{provKey: key, streams: provStreams}
				}
			}(pk, prov)
		}

		provWg.Wait()
		close(resChan)

		// Collect streams preserving provider priority order (desktop_nf > desktop_pv > desktop_hs)
		provMap := make(map[string][]StremioStream)
		for res := range resChan {
			provMap[res.provKey] = res.streams
		}

		for _, pk := range provKeys {
			if strms, exists := provMap[pk]; exists && len(strms) > 0 {
				streams = append(streams, strms...)
			}
		}

		// Deduplicate streams by URL
		seenURLs := make(map[string]bool)
		var uniqueStreams []StremioStream
		for _, strm := range streams {
			if strm.URL != "" && !seenURLs[strm.URL] {
				seenURLs[strm.URL] = true
				uniqueStreams = append(uniqueStreams, strm)
			}
		}
		streams = uniqueStreams

		jsonResponse(w, http.StatusOK, StremioStreamsResponse{Streams: streams})
		return
	}
}

// buildStremioStreamsForID constructs stream entries pointing to backend HLS relay
func (s *Server) buildStremioStreamsForID(ctx context.Context, selfBase, id, title, provKey string) []StremioStream {
	var streams []StremioStream

	streamBase := "https://backend.hprime.xyz"
	if strings.Contains(selfBase, "localhost") || strings.Contains(selfBase, "127.0.0.1") {
		streamBase = selfBase
	}

	desktopProv := provKey
	if !strings.HasPrefix(desktopProv, "desktop_") {
		desktopProv = "desktop_" + desktopProv
	}
	mobProv := strings.TrimPrefix(provKey, "desktop_")

	provDisplayName := "HPrime"
	sourceName := "HPrime Cloud CDN"
	switch desktopProv {
	case "desktop_nf":
		provDisplayName = "HPrime [Netflix]"
		sourceName = "Netflix CDN"
	case "desktop_pv":
		provDisplayName = "HPrime [Prime]"
		sourceName = "Prime Video CDN"
	case "desktop_hs", "desktop_dp":
		provDisplayName = "HPrime [Hotstar]"
		sourceName = "Hotstar CDN"
	case "desktop_mx", "mx", "mxplayer":
		provDisplayName = "HPrime [MXPlayer]"
		sourceName = "MXPlayer CDN"
	}

	// For MXPlayer, resolve direct CloudFront CDN stream ONLY
	if desktopProv == "desktop_mx" || provKey == "mx" || provKey == "mxplayer" {
		var p provider.Provider
		if pr, ok := s.providers[desktopProv]; ok {
			p = pr
		} else if pr, ok := s.providers[provKey]; ok {
			p = pr
		} else if pr, ok := s.providers["mx"]; ok {
			p = pr
		}
		if p != nil {
			res, err := p.Resolve(ctx, id, title)
			if err == nil && res != nil && len(res.Sources) > 0 {
				for _, src := range res.Sources {
					base := src.URL
					if idx := strings.LastIndex(src.URL, "/"); idx != -1 {
						base = src.URL[:idx+1]
					}
					audioURL := ""
					if strings.Contains(src.URL, "h264_") && !strings.HasSuffix(src.URL, "h264_high.m3u8") {
						audioURL = base + "audio_128000_0_96.m3u8"
					}
					behaviorHints := map[string]any{
						"notWebReady": false,
						"group":       "HPrime [MX Player]",
						"proxyHeaders": map[string]any{
							"request": map[string]string{
								"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
								"Referer":    "https://www.mxplayer.in/",
							},
						},
					}
					if audioURL != "" {
						behaviorHints["audioUrl"] = audioURL
					}
					streams = append(streams, StremioStream{
						Name:          fmt.Sprintf("HPrime [MX Player] • %s", src.Quality),
						Title:         fmt.Sprintf("⚡ HPrime [MX Player] • %s\n%s • Full HD • Direct CDN", src.Quality, title),
						URL:           src.URL,
						SourceName:    "MXPlayer CDN",
						Group:         "HPrime [MX Player]",
						BehaviorHints: behaviorHints,
						Subtitles: []StremioSubtitle{
							{
								ID:   "en",
								Lang: "English",
								URL:  base + "subtitle_eng.m3u8",
							},
						},
					})
				}
			}
		}
		return streams
	}

	// Collect subtitles (NetMirror upstream VTT)
	var subs []StremioSubtitle
	subs = append(subs, StremioSubtitle{
		ID:   "upstream_eng",
		Lang: "English",
		URL:  fmt.Sprintf("https://s35.freecdn34.top/subs/%s/eng.vtt", id),
	})

	// 1. HPrime Desktop Streams (NewTV Direct Relay - Full Multi-Audio & Subtitles)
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
			Name:       fmt.Sprintf("%s • %s", provDisplayName, q),
			Title:      fmt.Sprintf("⚡ %s • %s\n%s • %s", provDisplayName, q, title, desc),
			URL:        urlQ,
			SourceName: sourceName,
			BehaviorHints: map[string]any{
				"notWebReady": false,
			},
			Subtitles: subs,
		})
	}

	// 2. HPrime Mobile Streams (Mobile Direct Relay - High Speed Stream)
	for _, q := range []string{"1080p", "720p", "480p"} {
		urlQ := fmt.Sprintf("%s/v1/hls/playlist.m3u8?id=%s&provider=%s&q=%s",
			streamBase, url.QueryEscape(id), url.QueryEscape(mobProv), url.QueryEscape(q))

		desc := "Full HD • Mobile Relay"
		if q == "720p" {
			desc = "HD • Mobile Relay"
		} else if q == "480p" {
			desc = "SD • Mobile Relay"
		}

		streams = append(streams, StremioStream{
			Name:       fmt.Sprintf("%s [Mobile] • %s", provDisplayName, q),
			Title:      fmt.Sprintf("📱 %s [Mobile] • %s\n%s • %s", provDisplayName, q, title, desc),
			URL:        urlQ,
			SourceName: sourceName,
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

		imdbMeta := resolveImdbTitle(ctx, imdbID, mtype == "series")
		titleName := imdbMeta.Title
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

type resolvedImdbMeta struct {
	Title string
	Year  int
}

func resolveImdbTitle(ctx context.Context, imdbID string, isSeries bool) resolvedImdbMeta {
	client := &http.Client{Timeout: 10 * time.Second}
	mtype := "movie"
	if isSeries {
		mtype = "series"
	}
	url := fmt.Sprintf("https://v3-cinemeta.strem.io/meta/%s/%s.json", mtype, imdbID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return resolvedImdbMeta{}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return resolvedImdbMeta{}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resolvedImdbMeta{}
	}

	var data struct {
		Meta struct {
			Name        string `json:"name"`
			Year        string `json:"year"`
			ReleaseInfo string `json:"releaseInfo"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &data); err == nil {
		res := resolvedImdbMeta{Title: data.Meta.Name}
		yearStr := data.Meta.Year
		if yearStr == "" {
			yearStr = data.Meta.ReleaseInfo
		}
		re := regexp.MustCompile(`\b(19\d\d|20\d\d)\b`)
		if m := re.FindString(yearStr); m != "" {
			res.Year, _ = strconv.Atoi(m)
		}
		return res
	}
	return resolvedImdbMeta{}
}

func cleanTitleForMatch(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(b.String())
	if len(words) > 0 && words[0] == "the" {
		words = words[1:]
	}
	return strings.Join(words, " ")
}

func extractYear(s string) int {
	re := regexp.MustCompile(`\b(19\d\d|20\d\d)\b`)
	matches := re.FindAllString(s, -1)
	if len(matches) > 0 {
		if y, err := strconv.Atoi(matches[len(matches)-1]); err == nil {
			return y
		}
	}
	return 0
}

func checkYearCompatibility(targetYear, candidateYear int) bool {
	if targetYear > 0 && candidateYear > 0 {
		diff := targetYear - candidateYear
		if diff < -1 || diff > 1 {
			return false
		}
	}
	return true
}

func isStrictTitleMatch(targetTitle string, targetYear int, candidateTitle string, candidateYear int) bool {
	cTarget := cleanTitleForMatch(targetTitle)
	cCandidate := cleanTitleForMatch(candidateTitle)
	if cTarget == "" || cCandidate == "" {
		return false
	}

	if candidateYear == 0 {
		candidateYear = extractYear(candidateTitle)
	}

	// Exact cleaned match
	if cTarget == cCandidate {
		return checkYearCompatibility(targetYear, candidateYear)
	}

	// Check if candidate has year suffix (e.g. "dark matter 2024" vs "dark matter")
	if strings.HasPrefix(cCandidate, cTarget) {
		rem := strings.TrimSpace(strings.TrimPrefix(cCandidate, cTarget))
		if rem == "" {
			return checkYearCompatibility(targetYear, candidateYear)
		}
		if len(rem) == 4 {
			if y, err := strconv.Atoi(rem); err == nil && y >= 1900 && y <= 2100 {
				if candidateYear == 0 {
					candidateYear = y
				}
				return checkYearCompatibility(targetYear, candidateYear)
			}
		}
	}

	// Check if target has year suffix
	if strings.HasPrefix(cTarget, cCandidate) {
		rem := strings.TrimSpace(strings.TrimPrefix(cTarget, cCandidate))
		if rem == "" {
			return checkYearCompatibility(targetYear, candidateYear)
		}
		if len(rem) == 4 {
			if y, err := strconv.Atoi(rem); err == nil && y >= 1900 && y <= 2100 {
				return checkYearCompatibility(targetYear, candidateYear)
			}
		}
	}

	return false
}

func mapToStremioMeta(m map[string]any) StremioMeta {
	meta := StremioMeta{}
	if id, ok := m["id"].(string); ok {
		meta.ID = id
	}
	if tp, ok := m["type"].(string); ok {
		meta.Type = tp
	}
	if name, ok := m["name"].(string); ok {
		meta.Name = name
	}
	if poster, ok := m["poster"].(string); ok {
		meta.Poster = poster
	}
	if bg, ok := m["background"].(string); ok {
		meta.Background = bg
	}
	if desc, ok := m["description"].(string); ok {
		meta.Description = desc
	}
	if rel, ok := m["releaseInfo"].(string); ok {
		meta.ReleaseInfo = rel
	}
	if r, ok := m["imdbRating"].(string); ok {
		meta.IMDbRating = r
	}
	return meta
}

func fetchCinemetaCatalog(ctx context.Context, u string) (StremioCatalogResponse, bool) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return StremioCatalogResponse{}, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return StremioCatalogResponse{}, false
	}
	defer resp.Body.Close()

	var catResp StremioCatalogResponse
	if err := json.NewDecoder(resp.Body).Decode(&catResp); err != nil || len(catResp.Metas) == 0 {
		return StremioCatalogResponse{}, false
	}
	return catResp, true
}

func (s *Server) getCuratedBollywoodMetas(mtype string) []StremioMeta {
	if mtype == "movie" {
		return []StremioMeta{
			{ID: "tt15354916", Type: "movie", Name: "Jawan", Poster: "https://images.metahub.space/poster/medium/tt15354916/img", ReleaseInfo: "2023", IMDbRating: "7.0"},
			{ID: "tt12844910", Type: "movie", Name: "Pathaan", Poster: "https://images.metahub.space/poster/medium/tt12844910/img", ReleaseInfo: "2023", IMDbRating: "5.9"},
			{ID: "tt8178634", Type: "movie", Name: "RRR", Poster: "https://images.metahub.space/poster/medium/tt8178634/img", ReleaseInfo: "2022", IMDbRating: "7.8"},
			{ID: "tt13751694", Type: "movie", Name: "Animal", Poster: "https://images.metahub.space/poster/medium/tt13751694/img", ReleaseInfo: "2023", IMDbRating: "6.2"},
			{ID: "tt5074352", Type: "movie", Name: "Dangal", Poster: "https://images.metahub.space/poster/medium/tt5074352/img", ReleaseInfo: "2016", IMDbRating: "8.3"},
			{ID: "tt1187043", Type: "movie", Name: "3 Idiots", Poster: "https://images.metahub.space/poster/medium/tt1187043/img", ReleaseInfo: "2009", IMDbRating: "8.4"},
			{ID: "tt7838252", Type: "movie", Name: "K.G.F: Chapter 1", Poster: "https://images.metahub.space/poster/medium/tt7838252/img", ReleaseInfo: "2018", IMDbRating: "8.2"},
			{ID: "tt10698680", Type: "movie", Name: "K.G.F: Chapter 2", Poster: "https://images.metahub.space/poster/medium/tt10698680/img", ReleaseInfo: "2022", IMDbRating: "8.3"},
			{ID: "tt2631186", Type: "movie", Name: "Baahubali: The Beginning", Poster: "https://images.metahub.space/poster/medium/tt2631186/img", ReleaseInfo: "2015", IMDbRating: "8.0"},
			{ID: "tt2082197", Type: "movie", Name: "Barfi!", Poster: "https://images.metahub.space/poster/medium/tt2082197/img", ReleaseInfo: "2012", IMDbRating: "8.1"},
			{ID: "tt27510174", Type: "movie", Name: "Stree 2", Poster: "https://images.metahub.space/poster/medium/tt27510174/img", ReleaseInfo: "2024", IMDbRating: "7.1"},
		}
	}
	return []StremioMeta{
		{ID: "tt6077448", Type: "series", Name: "Sacred Games", Poster: "https://images.metahub.space/poster/medium/tt6077448/img", ReleaseInfo: "2018", IMDbRating: "8.5"},
		{ID: "tt6473300", Type: "series", Name: "Mirzapur", Poster: "https://images.metahub.space/poster/medium/tt6473300/img", ReleaseInfo: "2018", IMDbRating: "8.5"},
		{ID: "tt9544034", Type: "series", Name: "The Family Man", Poster: "https://images.metahub.space/poster/medium/tt9544034/img", ReleaseInfo: "2019", IMDbRating: "8.7"},
		{ID: "tt12004706", Type: "series", Name: "Panchayat", Poster: "https://images.metahub.space/poster/medium/tt12004706/img", ReleaseInfo: "2020", IMDbRating: "8.9"},
		{ID: "tt12392504", Type: "series", Name: "Scam 1992: The Harshad Mehta Story", Poster: "https://images.metahub.space/poster/medium/tt12392504/img", ReleaseInfo: "2020", IMDbRating: "9.3"},
		{ID: "tt15477488", Type: "series", Name: "Farzi", Poster: "https://images.metahub.space/poster/medium/tt15477488/img", ReleaseInfo: "2023", IMDbRating: "8.4"},
		{ID: "tt9680440", Type: "series", Name: "Paatal Lok", Poster: "https://images.metahub.space/poster/medium/tt9680440/img", ReleaseInfo: "2020", IMDbRating: "8.1"},
		{ID: "tt11912196", Type: "series", Name: "Asur", Poster: "https://images.metahub.space/poster/medium/tt11912196/img", ReleaseInfo: "2020", IMDbRating: "8.5"},
		{ID: "tt9432978", Type: "series", Name: "Kota Factory", Poster: "https://images.metahub.space/poster/medium/tt9432978/img", ReleaseInfo: "2019", IMDbRating: "9.0"},
	}
}

func (s *Server) getCuratedKoreanMetas(mtype string) []StremioMeta {
	if mtype == "movie" {
		return []StremioMeta{
			{ID: "tt6751668", Type: "movie", Name: "Parasite", Poster: "https://images.metahub.space/poster/medium/tt6751668/img", ReleaseInfo: "2019", IMDbRating: "8.5"},
			{ID: "tt5700672", Type: "movie", Name: "Train to Busan", Poster: "https://images.metahub.space/poster/medium/tt5700672/img", ReleaseInfo: "2016", IMDbRating: "7.6"},
			{ID: "tt4016934", Type: "movie", Name: "The Handmaiden", Poster: "https://images.metahub.space/poster/medium/tt4016934/img", ReleaseInfo: "2016", IMDbRating: "8.1"},
			{ID: "tt0364569", Type: "movie", Name: "Oldboy", Poster: "https://images.metahub.space/poster/medium/tt0364569/img", ReleaseInfo: "2003", IMDbRating: "8.3"},
			{ID: "tt15838850", Type: "movie", Name: "The Roundup", Poster: "https://images.metahub.space/poster/medium/tt15838850/img", ReleaseInfo: "2022", IMDbRating: "7.0"},
		}
	}
	return []StremioMeta{
		{ID: "tt10919420", Type: "series", Name: "Squid Game", Poster: "https://images.metahub.space/poster/medium/tt10919420/img", ReleaseInfo: "2021", IMDbRating: "8.0"},
		{ID: "tt14169960", Type: "series", Name: "All of Us Are Dead", Poster: "https://images.metahub.space/poster/medium/tt14169960/img", ReleaseInfo: "2022", IMDbRating: "7.5"},
		{ID: "tt10850932", Type: "series", Name: "Crash Landing on You", Poster: "https://images.metahub.space/poster/medium/tt10850932/img", ReleaseInfo: "2019", IMDbRating: "8.7"},
		{ID: "tt13433812", Type: "series", Name: "Vincenzo", Poster: "https://images.metahub.space/poster/medium/tt13433812/img", ReleaseInfo: "2021", IMDbRating: "8.4"},
		{ID: "tt21344706", Type: "series", Name: "The Glory", Poster: "https://images.metahub.space/poster/medium/tt21344706/img", ReleaseInfo: "2022", IMDbRating: "8.1"},
		{ID: "tt11612120", Type: "series", Name: "Sweet Home", Poster: "https://images.metahub.space/poster/medium/tt11612120/img", ReleaseInfo: "2020", IMDbRating: "7.3"},
		{ID: "tt6611916", Type: "series", Name: "Kingdom", Poster: "https://images.metahub.space/poster/medium/tt6611916/img", ReleaseInfo: "2019", IMDbRating: "8.3"},
		{ID: "tt11239552", Type: "series", Name: "Itaewon Class", Poster: "https://images.metahub.space/poster/medium/tt11239552/img", ReleaseInfo: "2020", IMDbRating: "8.2"},
		{ID: "tt29569035", Type: "series", Name: "My Demon", Poster: "https://images.metahub.space/poster/medium/tt29569035/img", ReleaseInfo: "2023", IMDbRating: "7.7"},
	}
}

// HandleNuvioCollections serves /collections.json and /nuvio/collections.json
func (s *Server) HandleNuvioCollections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=3600")

	addonID := "xyz.hprime.cncverse"

	collections := []map[string]any{
		{
			"id":               "collection-hprime-streaming",
			"title":            "Streaming Services",
			"pinToTop":         true,
			"showAllTab":       true,
			"focusGlowEnabled": true,
			"viewMode":         "FOLLOW_LAYOUT",
			"folders": []map[string]any{
				{
					"id":            "folder-netflix",
					"title":         "Netflix",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://nuvioapp.space/uploads/covers/0696cf9a-3612-4d9b-bb65-72c6c5a060ba.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "netflix", "type": "movie"},
						{"addonId": addonID, "catalogId": "netflix", "type": "series"},
					},
				},
				{
					"id":            "folder-prime",
					"title":         "Prime Video",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://media1.tenor.com/m/T7L_NCdPIvAAAAAC/prime-video.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "prime", "type": "movie"},
						{"addonId": addonID, "catalogId": "prime", "type": "series"},
					},
				},
				{
					"id":            "folder-disney",
					"title":         "Disney+ Hotstar",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://nuvioapp.space/uploads/covers/d18e4e34-ec05-4cee-87d0-586cd83779d9.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "hotstar", "type": "movie"},
						{"addonId": addonID, "catalogId": "hotstar", "type": "series"},
					},
				},
			},
		},
		{
			"id":               "collection-hprime-curated",
			"title":            "Curated Hubs",
			"pinToTop":         false,
			"showAllTab":       true,
			"focusGlowEnabled": true,
			"viewMode":         "FOLLOW_LAYOUT",
			"folders": []map[string]any{
				{
					"id":            "folder-anime",
					"title":         "Anime Universe",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://media1.tenor.com/m/v26a31c5r1wAAAAC/anime-aesthetic.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "anime", "type": "movie"},
						{"addonId": addonID, "catalogId": "anime", "type": "series"},
					},
				},
				{
					"id":            "folder-bollywood",
					"title":         "Bollywood Cinema",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://media1.tenor.com/m/o6o2gK8d578AAAAC/bollywood.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "bollywood", "type": "movie"},
						{"addonId": addonID, "catalogId": "bollywood", "type": "series"},
					},
				},
				{
					"id":            "folder-korean",
					"title":         "K-Drama World",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://media1.tenor.com/m/kS5T24j2YioAAAAC/kdrama.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "korean", "type": "movie"},
						{"addonId": addonID, "catalogId": "korean", "type": "series"},
					},
				},
				{
					"id":            "folder-action",
					"title":         "Action Blockbusters",
					"tileShape":     "LANDSCAPE",
					"coverImageUrl": "https://media1.tenor.com/m/f2eYmB9Yj-AAAAAC/action.gif",
					"catalogSources": []map[string]string{
						{"addonId": addonID, "catalogId": "action", "type": "movie"},
						{"addonId": addonID, "catalogId": "action", "type": "series"},
					},
				},
			},
		},
	}

	_ = json.NewEncoder(w).Encode(collections)
}
