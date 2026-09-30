package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type TMDBClient struct {
	apiKey     string
	httpClient *http.Client
	cacheMu    sync.RWMutex
	cache      map[string]cacheEntry
}

type cacheEntry struct {
	val       any
	expiresAt time.Time
}

func NewTMDBClient(apiKey string) *TMDBClient {
	return &TMDBClient{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		cache: make(map[string]cacheEntry),
	}
}

func (c *TMDBClient) HasKey() bool {
	return c != nil && c.apiKey != ""
}

func (c *TMDBClient) getCached(key string) (any, bool) {
	c.cacheMu.RLock()
	defer c.cacheMu.RUnlock()
	entry, ok := c.cache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.val, true
}

func (c *TMDBClient) setCached(key string, val any, ttl time.Duration) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	c.cache[key] = cacheEntry{
		val:       val,
		expiresAt: time.Now().Add(ttl),
	}
}

type TMDBFindResult struct {
	MovieResults []struct {
		ID            int     `json:"id"`
		Title         string  `json:"title"`
		OriginalTitle string  `json:"original_title"`
		Overview      string  `json:"overview"`
		PosterPath    string  `json:"poster_path"`
		BackdropPath  string  `json:"backdrop_path"`
		ReleaseDate   string  `json:"release_date"`
		VoteAverage   float64 `json:"vote_average"`
		GenreIDs      []int   `json:"genre_ids"`
	} `json:"movie_results"`
	TVResults []struct {
		ID           int     `json:"id"`
		Name         string  `json:"name"`
		OriginalName string  `json:"original_name"`
		Overview     string  `json:"overview"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		FirstAirDate string  `json:"first_air_date"`
		VoteAverage  float64 `json:"vote_average"`
		GenreIDs     []int   `json:"genre_ids"`
	} `json:"tv_results"`
}

type TMDBExternalIDs struct {
	IMDbID string `json:"imdb_id"`
}

type TMDBCredits struct {
	Cast []struct {
		Name        string `json:"name"`
		Character   string `json:"character"`
		ProfilePath string `json:"profile_path"`
	} `json:"cast"`
	Crew []struct {
		Name string `json:"name"`
		Job  string `json:"job"`
	} `json:"crew"`
}

type TMDBSeasonDetails struct {
	Episodes []struct {
		EpisodeNumber int     `json:"episode_number"`
		SeasonNumber  int     `json:"season_number"`
		Name          string  `json:"name"`
		Overview      string  `json:"overview"`
		StillPath     string  `json:"still_path"`
		AirDate       string  `json:"air_date"`
		VoteAverage   float64 `json:"vote_average"`
	} `json:"episodes"`
}

type TMDBDiscoverResult struct {
	Page    int `json:"page"`
	Results []struct {
		ID           int     `json:"id"`
		Title        string  `json:"title"`
		Name         string  `json:"name"`
		Overview     string  `json:"overview"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		ReleaseDate  string  `json:"release_date"`
		FirstAirDate string  `json:"first_air_date"`
		VoteAverage  float64 `json:"vote_average"`
	} `json:"results"`
	TotalPages int `json:"total_pages"`
}

// FindByIMDb looks up TMDB item by IMDb ID (tt...)
func (c *TMDBClient) FindByIMDb(ctx context.Context, imdbID, mediaType string) (int, map[string]any, error) {
	if !c.HasKey() {
		return 0, nil, fmt.Errorf("no tmdb key")
	}

	cacheKey := fmt.Sprintf("find:%s:%s", mediaType, imdbID)
	if val, ok := c.getCached(cacheKey); ok {
		parsed := val.(map[string]any)
		tmdbID := int(parsed["_tmdb_id"].(float64))
		return tmdbID, parsed, nil
	}

	u := fmt.Sprintf("https://api.themoviedb.org/3/find/%s?api_key=%s&external_source=imdb_id", imdbID, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, nil, fmt.Errorf("tmdb returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}

	var res TMDBFindResult
	if err := json.Unmarshal(body, &res); err != nil {
		return 0, nil, err
	}

	tmdbType := "movie"
	if mediaType == "series" || mediaType == "tv" {
		tmdbType = "series"
	}

	var tmdbID int
	var title, overview, posterPath, backdropPath, relDate string
	var voteAvg float64

	if tmdbType == "series" {
		if len(res.TVResults) == 0 {
			return 0, nil, fmt.Errorf("no tv results for %s", imdbID)
		}
		item := res.TVResults[0]
		tmdbID = item.ID
		title = item.Name
		if title == "" {
			title = item.OriginalName
		}
		overview = item.Overview
		posterPath = item.PosterPath
		backdropPath = item.BackdropPath
		relDate = item.FirstAirDate
		voteAvg = item.VoteAverage
	} else {
		if len(res.MovieResults) == 0 {
			return 0, nil, fmt.Errorf("no movie results for %s", imdbID)
		}
		item := res.MovieResults[0]
		tmdbID = item.ID
		title = item.Title
		if title == "" {
			title = item.OriginalTitle
		}
		overview = item.Overview
		posterPath = item.PosterPath
		backdropPath = item.BackdropPath
		relDate = item.ReleaseDate
		voteAvg = item.VoteAverage
	}

	var poster, bg string
	if posterPath != "" {
		poster = "https://image.tmdb.org/t/p/w500" + posterPath
	}
	if backdropPath != "" {
		bg = "https://image.tmdb.org/t/p/original" + backdropPath
	}

	metaObj := map[string]any{
		"_tmdb_id":    float64(tmdbID),
		"id":          imdbID,
		"type":        mediaType,
		"name":        title,
		"description": overview,
		"poster":      poster,
		"background":  bg,
		"releaseInfo": relDate,
		"imdbRating":  fmt.Sprintf("%.1f", voteAvg),
	}

	c.setCached(cacheKey, metaObj, 24*time.Hour)
	return tmdbID, metaObj, nil
}

// GetIMDbID resolves TMDB ID to IMDb ID
func (c *TMDBClient) GetIMDbID(ctx context.Context, tmdbID int, mediaType string) (string, error) {
	if !c.HasKey() {
		return "", fmt.Errorf("no tmdb key")
	}

	tmdbType := "movie"
	if mediaType == "series" || mediaType == "tv" {
		tmdbType = "tv"
	}

	cacheKey := fmt.Sprintf("imdb:%s:%d", tmdbType, tmdbID)
	if val, ok := c.getCached(cacheKey); ok {
		return val.(string), nil
	}

	u := fmt.Sprintf("https://api.themoviedb.org/3/%s/%d/external_ids?api_key=%s", tmdbType, tmdbID, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return "", err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	var ext TMDBExternalIDs
	if err := json.NewDecoder(resp.Body).Decode(&ext); err != nil {
		return "", err
	}

	if ext.IMDbID != "" {
		c.setCached(cacheKey, ext.IMDbID, 7*24*time.Hour)
	}
	return ext.IMDbID, nil
}

// GetCredits fetches cast and crew
func (c *TMDBClient) GetCredits(ctx context.Context, tmdbID int, mediaType string) ([]string, []map[string]any, []string, []string) {
	if !c.HasKey() {
		return nil, nil, nil, nil
	}

	tmdbType := "movie"
	if mediaType == "series" || mediaType == "tv" {
		tmdbType = "tv"
	}

	cacheKey := fmt.Sprintf("credits:%s:%d", tmdbType, tmdbID)
	if val, ok := c.getCached(cacheKey); ok {
		parsed := val.(map[string]any)
		var castNames, dirs, writers []string
		if cn, ok := parsed["castNames"].([]string); ok {
			castNames = cn
		}
		var fullCast []map[string]any
		if fc, ok := parsed["fullCast"].([]map[string]any); ok {
			fullCast = fc
		}
		if d, ok := parsed["directors"].([]string); ok {
			dirs = d
		}
		if w, ok := parsed["writers"].([]string); ok {
			writers = w
		}
		return castNames, fullCast, dirs, writers
	}

	u := fmt.Sprintf("https://api.themoviedb.org/3/%s/%d/credits?api_key=%s", tmdbType, tmdbID, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, nil, nil, nil
	}

	resp, err := c.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return nil, nil, nil, nil
	}
	defer resp.Body.Close()

	var creds TMDBCredits
	if err := json.NewDecoder(resp.Body).Decode(&creds); err != nil {
		return nil, nil, nil, nil
	}

	var castNames []string
	var fullCast []map[string]any
	for i, member := range creds.Cast {
		if i >= 10 {
			break
		}
		castNames = append(castNames, member.Name)
		item := map[string]any{
			"name":      member.Name,
			"character": member.Character,
		}
		if member.ProfilePath != "" {
			item["thumbnail"] = "https://image.tmdb.org/t/p/w185" + member.ProfilePath
		}
		fullCast = append(fullCast, item)
	}

	var dirs, writers []string
	for _, cr := range creds.Crew {
		if cr.Job == "Director" && len(dirs) < 3 {
			dirs = append(dirs, cr.Name)
		} else if (cr.Job == "Writer" || cr.Job == "Screenplay") && len(writers) < 3 {
			writers = append(writers, cr.Name)
		}
	}

	saveObj := map[string]any{
		"castNames": castNames,
		"fullCast":  fullCast,
		"directors": dirs,
		"writers":   writers,
	}
	c.setCached(cacheKey, saveObj, 24*time.Hour)
	return castNames, fullCast, dirs, writers
}

// GetSeasonVideos fetches episode list with thumbnails for a season
func (c *TMDBClient) GetSeasonVideos(ctx context.Context, tmdbID int, seasonNum int, imdbID string) ([]map[string]any, error) {
	if !c.HasKey() {
		return nil, fmt.Errorf("no tmdb key")
	}

	cacheKey := fmt.Sprintf("season:%d:%d:%s", tmdbID, seasonNum, imdbID)
	if val, ok := c.getCached(cacheKey); ok {
		return val.([]map[string]any), nil
	}

	u := fmt.Sprintf("https://api.themoviedb.org/3/tv/%d/season/%d?api_key=%s", tmdbID, seasonNum, c.apiKey)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var sDet TMDBSeasonDetails
	if err := json.NewDecoder(resp.Body).Decode(&sDet); err != nil {
		return nil, err
	}

	var videos []map[string]any
	for _, ep := range sDet.Episodes {
		epObj := map[string]any{
			"id":       fmt.Sprintf("%s:%d:%d", imdbID, ep.SeasonNumber, ep.EpisodeNumber),
			"title":    ep.Name,
			"season":   ep.SeasonNumber,
			"episode":  ep.EpisodeNumber,
			"overview": ep.Overview,
			"released": ep.AirDate,
		}
		if ep.StillPath != "" {
			epObj["thumbnail"] = "https://image.tmdb.org/t/p/w300" + ep.StillPath
		}
		videos = append(videos, epObj)
	}

	c.setCached(cacheKey, videos, 24*time.Hour)
	return videos, nil
}

// Discover fetches TMDB Discover results and converts them to Stremio meta items
func (c *TMDBClient) Discover(ctx context.Context, mediaType string, queryParams string, page int) ([]map[string]any, error) {
	if !c.HasKey() {
		return nil, fmt.Errorf("no tmdb key")
	}

	tmdbType := "movie"
	if mediaType == "series" || mediaType == "tv" {
		tmdbType = "tv"
	}

	cacheKey := fmt.Sprintf("discover:%s:%s:%d", tmdbType, queryParams, page)
	if val, ok := c.getCached(cacheKey); ok {
		return val.([]map[string]any), nil
	}

	u := fmt.Sprintf("https://api.themoviedb.org/3/discover/%s?api_key=%s&page=%d&include_adult=false&%s", tmdbType, c.apiKey, page, queryParams)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var disc TMDBDiscoverResult
	if err := json.NewDecoder(resp.Body).Decode(&disc); err != nil {
		return nil, err
	}

	var metas []map[string]any
	var wg sync.WaitGroup
	var mu sync.Mutex

	sem := make(chan struct{}, 10) // Concurrency limit

	for _, item := range disc.Results {
		if item.PosterPath == "" {
			continue
		}
		title := item.Title
		if title == "" {
			title = item.Name
		}
		if title == "" {
			continue
		}

		relDate := item.ReleaseDate
		if relDate == "" {
			relDate = item.FirstAirDate
		}
		var year string
		if len(relDate) >= 4 {
			year = relDate[:4]
		}

		poster := "https://image.tmdb.org/t/p/w500" + item.PosterPath
		var bg string
		if item.BackdropPath != "" {
			bg = "https://image.tmdb.org/t/p/original" + item.BackdropPath
		}
		rating := fmt.Sprintf("%.1f", item.VoteAverage)

		tmdbID := item.ID
		overview := item.Overview

		wg.Add(1)
		go func(tID int, tTitle, p, b, y, r, o string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			imdbID, err := c.GetIMDbID(ctx, tID, mediaType)
			if err != nil || imdbID == "" {
				return
			}

			metaItem := map[string]any{
				"id":          imdbID,
				"type":        mediaType,
				"name":        tTitle,
				"poster":      p,
				"background":  b,
				"releaseInfo": y,
				"imdbRating":  r,
				"description": o,
			}

			mu.Lock()
			metas = append(metas, metaItem)
			mu.Unlock()
		}(tmdbID, title, poster, bg, year, rating, overview)
	}

	wg.Wait()
	c.setCached(cacheKey, metas, 2*time.Hour)
	return metas, nil
}
