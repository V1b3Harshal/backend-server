package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"cncverse-service/internal/core"
)

// SearchOnlineSubtitles queries Cinemeta and OpenSubtitles v3 for online subtitles.
func SearchOnlineSubtitles(ctx context.Context, query string) ([]core.OnlineSubtitleItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	// Step 1: Resolve IMDb ID using Cinemeta
	imdbID, mediaType := resolveImdbID(ctx, q)
	if imdbID == "" {
		return nil, fmt.Errorf("no IMDb match found for query: %s", q)
	}

	// Step 2: Query OpenSubtitles v3 (Stremio open protocol)
	subType := "movie"
	subQuery := imdbID
	if mediaType == "series" {
		subType = "series"
		subQuery = fmt.Sprintf("%s:1:1", imdbID)
	}

	subURL := fmt.Sprintf("https://opensubtitles-v3.strem.io/subtitles/%s/%s.json", subType, url.PathEscape(subQuery))
	req, err := http.NewRequestWithContext(ctx, "GET", subURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("opensubtitles returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data struct {
		Subtitles []struct {
			ID               any    `json:"id"`
			Lang             string `json:"lang"`
			URL              string `json:"url"`
			SubtitleFileName string `json:"subtitleFileName"`
		} `json:"subtitles"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("failed parsing opensubtitles response: %w", err)
	}

	var results []core.OnlineSubtitleItem
	for _, s := range data.Subtitles {
		if s.URL == "" {
			continue
		}
		name := s.SubtitleFileName
		if name == "" {
			name = fmt.Sprintf("%s Subtitle", strings.ToUpper(s.Lang))
		}
		results = append(results, core.OnlineSubtitleItem{
			ID:       fmt.Sprintf("%v", s.ID),
			Language: s.Lang,
			Name:     name,
			URL:      s.URL,
		})
	}

	return results, nil
}

func resolveImdbID(ctx context.Context, query string) (string, string) {
	client := &http.Client{Timeout: 8 * time.Second}
	qEscaped := url.PathEscape(query)

	for _, mtype := range []string{"movie", "series"} {
		cURL := fmt.Sprintf("https://v3-cinemeta.strem.io/catalog/%s/top/search=%s.json", mtype, qEscaped)
		req, err := http.NewRequestWithContext(ctx, "GET", cURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}

		var cData struct {
			Metas []struct {
				IMDbID string `json:"imdb_id"`
				Name   string `json:"name"`
			} `json:"metas"`
		}
		if err := json.Unmarshal(body, &cData); err == nil && len(cData.Metas) > 0 {
			if cData.Metas[0].IMDbID != "" {
				return cData.Metas[0].IMDbID, mtype
			}
		}
	}

	return "", ""
}
