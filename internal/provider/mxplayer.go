package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/core"
)

const (
	mxDefaultBaseURL = "https://www.mxplayer.in"
	mxDefaultAPIURL  = "https://api.mxplayer.in/v1/web"
	mxDefaultCDNURL  = "https://d3sgzbosmwirao.cloudfront.net/"
	mxDefaultImgURL  = "https://qqcdnpictest.mxplay.com/"
	mxDefaultUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	seasonAPIRegex = regexp.MustCompile(`detail/tab/(?:aroundcurrent)?episodes\?type=season&id=([a-f0-9]+)`)
	seasonObjRegex = regexp.MustCompile(`"id":"([a-f0-9]{32})"[^}]*"type":"season"|"type":"season"[^}]*"id":"([a-f0-9]{32})"`)
)

// MXPlayerProvider implements the Provider interface for Amazon MX Player.
type MXPlayerProvider struct {
	client       *http.Client
	directClient *http.Client
	baseURL      string
	apiURL       string
	cdnURL       string
	imgURL       string

	cacheMu sync.RWMutex
	cache   map[string]*mxCachedItem
}

type mxCachedItem struct {
	item      *mxItem
	expiresAt time.Time
}

// MXPlayer API Data Structures

type mxSearchResponse struct {
	Sections []struct {
		Items []mxItem `json:"items"`
	} `json:"sections"`
}

type mxEpisodesResponse struct {
	Items []mxItem `json:"items"`
}

type mxBrowseItemResponse struct {
	Items []mxItem `json:"items"`
}

type mxItem struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Type        string        `json:"type"` // "movie", "tvshow", "episode"
	ReleaseDate string        `json:"releaseDate"`
	Description string        `json:"description"`
	Sequence    int           `json:"sequence"`
	ShareURL    string        `json:"shareUrl"`
	VideoHash   string        `json:"videoHash"`
	ImageInfo   []mxImageInfo `json:"imageInfo"`
	Stream      *mxStream     `json:"stream"`
}

type mxImageInfo struct {
	URL   string `json:"url"`
	Type  string `json:"type"`
	Style string `json:"style"`
}

type mxStream struct {
	Provider   string          `json:"provider"`
	Dash       *mxStreamFormat `json:"dash"`
	Hls        *mxStreamFormat `json:"hls"`
	ThirdParty *mxThirdParty   `json:"thirdParty"`
	Mxplay     *mxMxplayStream `json:"mxplay"`
}

type mxStreamFormat struct {
	High string `json:"high"`
	Main string `json:"main"`
	Base string `json:"base"`
}

type mxThirdParty struct {
	HlsURL  string `json:"hlsUrl"`
	DashURL string `json:"dashUrl"`
}

type mxMxplayStream struct {
	Hls  *mxStreamFormat `json:"hls"`
	Dash *mxStreamFormat `json:"dash"`
}

// NewMXPlayerProvider creates a new MXPlayer provider with adaptive configuration.
func NewMXPlayerProvider(httpClient, directClient *http.Client, customBaseURL, customApiURL, customCdnURL, customImgURL string) *MXPlayerProvider {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 20 * time.Second,
		}
	}
	if directClient == nil {
		directClient = &http.Client{
			Timeout: 20 * time.Second,
		}
	}

	baseURL := mxDefaultBaseURL
	if strings.TrimSpace(customBaseURL) != "" {
		baseURL = strings.TrimRight(customBaseURL, "/")
	}

	apiURL := mxDefaultAPIURL
	if strings.TrimSpace(customApiURL) != "" {
		apiURL = strings.TrimRight(customApiURL, "/")
	}

	cdnURL := mxDefaultCDNURL
	if strings.TrimSpace(customCdnURL) != "" {
		cdnURL = strings.TrimRight(customCdnURL, "/") + "/"
	}

	imgURL := mxDefaultImgURL
	if strings.TrimSpace(customImgURL) != "" {
		imgURL = strings.TrimRight(customImgURL, "/") + "/"
	}

	return &MXPlayerProvider{
		client:       httpClient,
		directClient: directClient,
		baseURL:      baseURL,
		apiURL:       apiURL,
		cdnURL:       cdnURL,
		imgURL:       imgURL,
		cache:        make(map[string]*mxCachedItem),
	}
}

func (p *MXPlayerProvider) executeRequest(ctx context.Context, method, reqURL string, bodyBytes []byte) (*http.Response, error) {
	newReq := func() (*http.Request, error) {
		var bodyReader io.Reader
		if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
		if err != nil {
			return nil, err
		}
		p.setMXHeaders(req, len(bodyBytes) > 0)
		return req, nil
	}

	// 1. Direct fetch first (MXPlayer requires clean direct/residential IP, cloud proxies often 403)
	if p.directClient != nil {
		req, err := newReq()
		if err == nil {
			resp, err := p.directClient.Do(req)
			if err == nil && resp.StatusCode == http.StatusOK {
				return resp, nil
			}
			if resp != nil {
				resp.Body.Close()
			}
		}
	}

	// 2. Fallback to client pool
	req, err := newReq()
	if err != nil {
		return nil, err
	}
	return p.client.Do(req)
}

func (p *MXPlayerProvider) setMXHeaders(req *http.Request, isPost bool) {
	req.Header.Set("User-Agent", mxDefaultUA)
	req.Header.Set("Referer", p.baseURL+"/")
	req.Header.Set("Origin", p.baseURL)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-IN,en-US;q=0.9,en;q=0.8,hi;q=0.7")
	req.Header.Set("X-Forwarded-For", "49.36.128.1")
	req.Header.Set("X-Real-IP", "49.36.128.1")
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-site")
	req.Header.Set("sec-ch-ua", `"Google Chrome";v="131", "Chromium";v="131", "Not_A Brand";v="24"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)
	if isPost {
		req.Header.Set("Content-Type", "application/json")
	}
}

func (p *MXPlayerProvider) Name() string {
	return "MXPlayer"
}

func (p *MXPlayerProvider) OTT() string {
	return "mx"
}

// Search queries MXPlayer search API and returns formatted items.
func (p *MXPlayerProvider) Search(ctx context.Context, query string) ([]core.SearchItem, error) {
	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return nil, nil
	}

	searchURL := fmt.Sprintf("%s/search/resultv2?query=%s&device-density=2&platform=com.mxplay.desktop&content-languages=hi,en",
		p.apiURL, url.QueryEscape(cleanQuery))

	resp, err := p.executeRequest(ctx, "POST", searchURL, []byte("{}"))
	if err != nil {
		return nil, fmt.Errorf("mxplayer search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mxplayer search returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var searchResp mxSearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, fmt.Errorf("failed to parse mxplayer search response: %w", err)
	}

	var results []core.SearchItem
	seen := make(map[string]bool)

	for _, sec := range searchResp.Sections {
		for _, it := range sec.Items {
			if it.ID == "" || seen[it.ID] {
				continue
			}
			seen[it.ID] = true

			// Cache item copy for fast details and stream resolution
			itemCopy := it
			p.putCache(it.ID, &itemCopy, 30*time.Minute)

			itemType := "movie"
			if it.Type == "tvshow" || it.Type == "series" {
				itemType = "series"
			} else if it.Type == "episode" {
				itemType = "episode"
			}

			posterURL := p.extractPoster(it.ImageInfo)

			results = append(results, core.SearchItem{
				ID:        it.ID,
				Title:     it.Title,
				Provider:  p.Name(),
				Type:      itemType,
				PosterURL: posterURL,
			})
		}
	}

	return results, nil
}

// GetDetails fetches full metadata for movies or series episodes.
func (p *MXPlayerProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	cached := p.getCache(id)
	title := id
	plot := ""
	year := ""
	shareURL := ""
	isSeries := false

	posterURL := ""
	if cached != nil {
		title = cached.Title
		plot = cached.Description
		shareURL = cached.ShareURL
		posterURL = p.extractPoster(cached.ImageInfo)
		if cached.ReleaseDate != "" && len(cached.ReleaseDate) >= 4 {
			year = cached.ReleaseDate[:4]
		}
		if cached.Type == "tvshow" || cached.Type == "series" {
			isSeries = true
		}
	}

	details := &core.MediaDetails{
		ID:        id,
		Title:     title,
		Provider:  p.Name(),
		Year:      year,
		Plot:      plot,
		PosterURL: posterURL,
	}

	// If series, fetch seasons and episode structure
	if isSeries || shareURL != "" {
		episodes, err := p.fetchSeriesEpisodes(ctx, id, shareURL)
		if err == nil && len(episodes) > 0 {
			details.Episodes = episodes
		}
	}

	return details, nil
}

var directCloudFrontRegex = regexp.MustCompile(`https://d3sgzbosmwirao\.cloudfront\.net/[^\s"'\\]+h264_high\.m3u8`)
var directTitleRegex = regexp.MustCompile(`"name":\[\{"@language":"[^"]*","@value":"([^"]+)"\}\]`)

func (p *MXPlayerProvider) fetchDirectStreamPage(ctx context.Context, id, shareURL string) (string, string) {
	var endpoints []string
	if shareURL != "" {
		endpoints = append(endpoints, fmt.Sprintf("%s/%s", p.baseURL, strings.TrimPrefix(shareURL, "/")))
	}
	endpoints = append(endpoints,
		fmt.Sprintf("%s/detail/movie/%s", p.baseURL, id),
		fmt.Sprintf("%s/detail/episode/%s", p.baseURL, id),
		fmt.Sprintf("%s/detail/video/%s", p.baseURL, id),
		fmt.Sprintf("%s/detail/show/%s", p.baseURL, id),
	)

	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, "GET", ep, nil)
		if err != nil {
			continue
		}
		p.setMXHeaders(req, false)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Sec-Fetch-Dest", "document")
		req.Header.Set("Sec-Fetch-Mode", "navigate")

		var resp *http.Response
		if p.directClient != nil {
			resp, _ = p.directClient.Do(req)
		}
		if resp == nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			req2, _ := http.NewRequestWithContext(ctx, "GET", ep, nil)
			p.setMXHeaders(req2, false)
			req2.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
			req2.Header.Set("Sec-Fetch-Dest", "document")
			req2.Header.Set("Sec-Fetch-Mode", "navigate")
			resp, err = p.client.Do(req2)
		}
		if err != nil || resp == nil {
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		bodyStr := strings.ReplaceAll(string(body), `\/`, `/`)
		if m := directCloudFrontRegex.FindString(bodyStr); m != "" {
			docTitle := ""
			if tm := directTitleRegex.FindStringSubmatch(bodyStr); len(tm) >= 2 {
				docTitle = tm[1]
			}
			return m, docTitle
		}
	}
	return "", ""
}

func (p *MXPlayerProvider) extractDirectSources(hlsHighURL string) []core.StreamSource {
	base := hlsHighURL
	if idx := strings.LastIndex(hlsHighURL, "/"); idx != -1 {
		base = hlsHighURL[:idx+1]
	}

	headers := map[string]string{
		"User-Agent": mxDefaultUA,
		"Referer":    p.baseURL + "/",
	}

	return []core.StreamSource{
		{
			Quality: "1080p",
			URL:     base + "h264_1080_high_5800k.m3u8",
			Type:    "hls",
			Headers: headers,
		},
		{
			Quality: "720p",
			URL:     base + "h264_720_high_3000k.m3u8",
			Type:    "hls",
			Headers: headers,
		},
		{
			Quality: "480p",
			URL:     base + "h264_480_high_1750k.m3u8",
			Type:    "hls",
			Headers: headers,
		},
		{
			Quality: "Auto (Adaptive)",
			URL:     hlsHighURL,
			Type:    "hls",
			Headers: headers,
		},
	}
}

// Resolve returns the direct CloudFront CDN stream for the given item ID.
func (p *MXPlayerProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	cleanID := strings.TrimPrefix(id, "cnc_")
	cleanID = strings.TrimPrefix(cleanID, "mx_")

	var debugInfo []string

	// 1. Check local cache
	cached := p.getCache(cleanID)
	if cached == nil {
		cached = p.getCache(id)
	}
	if cached != nil {
		sources := p.extractStreamSources(cached.Stream, cached.VideoHash)
		if len(sources) > 0 {
			return p.buildResolveResult(cached.Title, sources), nil
		}
		debugInfo = append(debugInfo, "cache_hit_but_no_sources")
	} else {
		debugInfo = append(debugInfo, "cache_miss")
	}

	// 2. Direct Web Detail Extraction (fastest & genuine CloudFront HLS source)
	streamURL, docTitle := p.fetchDirectStreamPage(ctx, cleanID, "")
	if streamURL != "" {
		resTitle := docTitle
		if resTitle == "" {
			resTitle = title
		}
		sources := p.extractDirectSources(streamURL)
		if len(sources) > 0 {
			return p.buildResolveResult(resTitle, sources), nil
		}
		debugInfo = append(debugInfo, "direct_web_hit_but_sources_empty")
	} else {
		debugInfo = append(debugInfo, "direct_web_miss")
	}

	// 3. Fallback: Search by title if available
	if title != "" {
		items, err := p.Search(ctx, title)
		if err != nil {
			debugInfo = append(debugInfo, fmt.Sprintf("search_err:%v", err))
		} else {
			debugInfo = append(debugInfo, fmt.Sprintf("search_items_count:%d", len(items)))
			for _, item := range items {
				if item.ID == cleanID || item.ID == id || strings.EqualFold(strings.TrimSpace(item.Title), strings.TrimSpace(title)) {
					c := p.getCache(item.ID)
					if c != nil {
						sources := p.extractStreamSources(c.Stream, c.VideoHash)
						if len(sources) > 0 {
							return p.buildResolveResult(c.Title, sources), nil
						}
						debugInfo = append(debugInfo, fmt.Sprintf("item_%s_sources_0(hash=%s)", item.ID, c.VideoHash))
					} else {
						debugInfo = append(debugInfo, fmt.Sprintf("item_%s_cache_nil", item.ID))
					}
					// Also try direct web page with item.ID and item.ShareURL
					if c != nil && c.ShareURL != "" {
						if sURL, _ := p.fetchDirectStreamPage(ctx, item.ID, c.ShareURL); sURL != "" {
							sources := p.extractDirectSources(sURL)
							if len(sources) > 0 {
								return p.buildResolveResult(item.Title, sources), nil
							}
						}
					}
				}
			}
		}
	} else {
		debugInfo = append(debugInfo, "title_empty")
	}

	// 4. Fallback: Try direct browseItem API if movie ID
	directItem, err := p.fetchBrowseItem(ctx, cleanID)
	if err != nil && cleanID != id {
		directItem, err = p.fetchBrowseItem(ctx, id)
	}
	if err == nil && directItem != nil {
		p.putCache(directItem.ID, directItem, 30*time.Minute)
		sources := p.extractStreamSources(directItem.Stream, directItem.VideoHash)
		if len(sources) > 0 {
			return p.buildResolveResult(directItem.Title, sources), nil
		}
		debugInfo = append(debugInfo, "browse_item_sources_0")
	} else {
		debugInfo = append(debugInfo, fmt.Sprintf("browse_item_err:%v", err))
	}

	return nil, fmt.Errorf("no streams found on mxplayer for id '%s' title '%s' [diag: %s]", id, title, strings.Join(debugInfo, ", "))
}

// GetFeed returns dynamic home catalog shelves from MXPlayer.
func (p *MXPlayerProvider) GetFeed(ctx context.Context) (*core.FeedResponse, error) {
	shelves := []struct {
		title    string
		genreID  string
		itemType int
	}{
		{"Top MX Web Shows", "b413dff55bdad743c577a8bea3b65044", 2},
		{"Action & Crime Thrillers", "2dd5daf25be5619543524f360c73c3d8", 2},
		{"Bollywood Blockbusters", "", 1},
	}

	var sections []core.FeedSection

	for _, shelf := range shelves {
		feedURL := fmt.Sprintf("%s/detail/browseItem?&pageNum=1&pageSize=20&isCustomized=true&type=%d", p.apiURL, shelf.itemType)
		if shelf.genreID != "" {
			feedURL += fmt.Sprintf("&genreFilterIds=%s", shelf.genreID)
		}

		resp, err := p.executeRequest(ctx, "GET", feedURL, nil)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var bResp mxBrowseItemResponse
		if err := json.Unmarshal(body, &bResp); err != nil {
			continue
		}

		var items []core.SearchItem
		for _, it := range bResp.Items {
			if it.ID == "" {
				continue
			}
			itemCopy := it
			p.putCache(it.ID, &itemCopy, 30*time.Minute)

			itemType := "movie"
			if it.Type == "tvshow" || it.Type == "series" {
				itemType = "series"
			}
			items = append(items, core.SearchItem{
				ID:        it.ID,
				Title:     it.Title,
				Provider:  p.Name(),
				Type:      itemType,
				PosterURL: p.extractPoster(it.ImageInfo),
			})
		}

		if len(items) > 0 {
			sections = append(sections, core.FeedSection{
				Title: shelf.title,
				Items: items,
			})
		}
	}

	var featured *core.SearchItem
	if len(sections) > 0 && len(sections[0].Items) > 0 {
		featured = &sections[0].Items[0]
	}

	return &core.FeedResponse{
		Provider: p.Name(),
		Featured: featured,
		Sections: sections,
	}, nil
}

// BrowseShelf fetches items for a specific shelf/catalog ID.
type mxTabResponse struct {
	Sections []struct {
		ID    string   `json:"id"`
		Title string   `json:"title"`
		Type  string   `json:"type"`
		Items []mxItem `json:"items"`
	} `json:"sections"`
}

// Supports: "mx_shows", "mx_thrillers", "mx_movies"
func (p *MXPlayerProvider) BrowseShelf(ctx context.Context, shelfKey string) ([]core.SearchItem, error) {
	tabID := ""
	itemType := 2
	switch shelfKey {
	case "mx_shows", "mxplayer", "mx":
		tabID = "7694f56f59238654b3a6303885f9166f" // MX Web Shows Tab
		itemType = 2
	case "mx_movies":
		tabID = "08f8fce450d1ecf00efa820f611cf57b" // MX Movies Tab
		itemType = 1
	case "mx_thrillers":
		tabID = "7694f56f59238654b3a6303885f9166f" // Filtered from Shows
		itemType = 2
	case "mx_vdesi":
		tabID = "2314f9c343fc26de17fe0541e83a49df" // MX VDesi Tab
		itemType = 2
	}

	// 1. Try curated Tab endpoint first
	if tabID != "" {
		tabURL := fmt.Sprintf("%s/home/tab/%s", p.apiURL, tabID)
		resp, err := p.executeRequest(ctx, "GET", tabURL, nil)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			var tResp mxTabResponse
			if jsonErr := json.Unmarshal(body, &tResp); jsonErr == nil && len(tResp.Sections) > 0 {
				var items []core.SearchItem
				seen := make(map[string]bool)

				for _, sec := range tResp.Sections {
					for _, it := range sec.Items {
						if it.ID == "" || seen[it.ID] {
							continue
						}
						// For thrillers, prioritize thriller / action titles
						if shelfKey == "mx_thrillers" {
							low := strings.ToLower(it.Title + " " + it.Description)
							isThriller := strings.Contains(low, "thriller") || strings.Contains(low, "crime") ||
								strings.Contains(low, "cop") || strings.Contains(low, "murder") ||
								strings.Contains(low, "investig") || strings.Contains(low, "mystery") ||
								strings.Contains(low, "gangster") || strings.Contains(low, "aashram") ||
								strings.Contains(low, "bhaukaal") || strings.Contains(low, "apharan") ||
								strings.Contains(low, "raktanchal") || strings.Contains(low, "bisaat") ||
								strings.Contains(low, "bullets") || strings.Contains(low, "high")
							if !isThriller && len(items) >= 12 {
								continue
							}
						}

						seen[it.ID] = true
						itemCopy := it
						p.putCache(it.ID, &itemCopy, 1*time.Hour)

						mediaType := "movie"
						if it.Type == "tvshow" || it.Type == "series" || itemType == 2 {
							mediaType = "series"
						}

						items = append(items, core.SearchItem{
							ID:        it.ID,
							Title:     it.Title,
							Provider:  p.Name(),
							Type:      mediaType,
							PosterURL: p.extractPoster(it.ImageInfo),
						})
						if len(items) >= 24 {
							break
						}
					}
					if len(items) >= 24 {
						break
					}
				}

				if len(items) > 0 {
					return items, nil
				}
			}
		}
	}

	// 2. Fallback to BrowseItem endpoint
	genreID := ""
	if shelfKey == "mx_thrillers" {
		genreID = "2dd5daf25be5619543524f360c73c3d8"
	}
	feedURL := fmt.Sprintf("%s/detail/browseItem?&pageNum=1&pageSize=24&isCustomized=true&type=%d", p.apiURL, itemType)
	if genreID != "" {
		feedURL += fmt.Sprintf("&genreFilterIds=%s", genreID)
	}

	resp, err := p.executeRequest(ctx, "GET", feedURL, nil)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}

	var bResp mxBrowseItemResponse
	if err := json.Unmarshal(body, &bResp); err != nil {
		return nil, err
	}

	var items []core.SearchItem
	for _, it := range bResp.Items {
		if it.ID == "" {
			continue
		}
		itemCopy := it
		p.putCache(it.ID, &itemCopy, 1*time.Hour)

		mediaType := "movie"
		if it.Type == "tvshow" || it.Type == "series" || itemType == 2 {
			mediaType = "series"
		}
		items = append(items, core.SearchItem{
			ID:        it.ID,
			Title:     it.Title,
			Provider:  p.Name(),
			Type:      mediaType,
			PosterURL: p.extractPoster(it.ImageInfo),
		})
	}
	return items, nil
}

// Internal Helpers

func (p *MXPlayerProvider) fetchSeriesEpisodes(ctx context.Context, showID, shareURL string) ([]core.MediaEpisode, error) {
	var seasonIDs []string
	seenSeasons := make(map[string]bool)

	// 1. First query direct collection API for showID: /detail/collection?type=tvshow&id={showID}
	colURL := fmt.Sprintf("%s/detail/collection?type=tvshow&id=%s", p.apiURL, showID)
	if respCol, err := p.executeRequest(ctx, "GET", colURL, nil); err == nil {
		bodyCol, _ := io.ReadAll(respCol.Body)
		respCol.Body.Close()

		var cResp struct {
			Tabs []struct {
				Type       string `json:"type"`
				Containers []struct {
					ID   string `json:"id"`
					Type string `json:"type"`
				} `json:"containers"`
			} `json:"tabs"`
		}
		if err := json.Unmarshal(bodyCol, &cResp); err == nil {
			for _, tab := range cResp.Tabs {
				if strings.Contains(tab.Type, "episodes") {
					for _, cont := range tab.Containers {
						if cont.ID != "" && !seenSeasons[cont.ID] {
							seenSeasons[cont.ID] = true
							seasonIDs = append(seasonIDs, cont.ID)
						}
					}
				}
			}
		}
	}

	// 2. Fetch shareURL web page if no seasons found yet
	if len(seasonIDs) == 0 && shareURL != "" {
		webURL := p.baseURL + "/" + strings.TrimPrefix(shareURL, "/")
		if resp, err := p.executeRequest(ctx, "GET", webURL, nil); err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			bodyStr := string(body)

			matches := seasonAPIRegex.FindAllStringSubmatch(bodyStr, -1)
			for _, m := range matches {
				if len(m) >= 2 && !seenSeasons[m[1]] {
					seenSeasons[m[1]] = true
					seasonIDs = append(seasonIDs, m[1])
				}
			}

			objMatches := seasonObjRegex.FindAllStringSubmatch(bodyStr, -1)
			for _, m := range objMatches {
				idVal := m[1]
				if idVal == "" && len(m) >= 3 {
					idVal = m[2]
				}
				if idVal != "" && !seenSeasons[idVal] {
					seenSeasons[idVal] = true
					seasonIDs = append(seasonIDs, idVal)
				}
			}
		}
	}

	if len(seasonIDs) == 0 {
		// Fallback: Use showID as single season container
		seasonIDs = append(seasonIDs, showID)
	}

	var allEpisodes []core.MediaEpisode
	for sIdx, sID := range seasonIDs {
		seasonNum := sIdx + 1
		epURL := fmt.Sprintf("%s/detail/tab/tvshowepisodes?type=season&id=%s", p.apiURL, sID)
		resp, err := p.executeRequest(ctx, "GET", epURL, nil)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var epResp mxEpisodesResponse
		if err := json.Unmarshal(body, &epResp); err != nil {
			continue
		}

		for _, ep := range epResp.Items {
			if ep.ID == "" {
				continue
			}
			epCopy := ep
			p.putCache(ep.ID, &epCopy, 30*time.Minute)

			epNum := ep.Sequence
			if epNum <= 0 {
				epNum = len(allEpisodes) + 1
			}

			allEpisodes = append(allEpisodes, core.MediaEpisode{
				ID:      ep.ID,
				Title:   ep.Title,
				Season:  seasonNum,
				Episode: epNum,
			})
		}
	}

	return allEpisodes, nil
}

func (p *MXPlayerProvider) fetchBrowseItem(ctx context.Context, id string) (*mxItem, error) {
	// Try movie first (type=1)
	itemURL := fmt.Sprintf("%s/detail/browseItem?type=1&id=%s", p.apiURL, id)
	if resp, err := p.executeRequest(ctx, "GET", itemURL, nil); err == nil {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var bResp mxBrowseItemResponse
		if err := json.Unmarshal(body, &bResp); err == nil && len(bResp.Items) > 0 {
			return &bResp.Items[0], nil
		}
	}

	// Try series (type=2)
	seriesURL := fmt.Sprintf("%s/detail/browseItem?type=2&id=%s", p.apiURL, id)
	if resp2, err := p.executeRequest(ctx, "GET", seriesURL, nil); err == nil {
		body2, _ := io.ReadAll(resp2.Body)
		resp2.Body.Close()
		var bResp2 mxBrowseItemResponse
		if err := json.Unmarshal(body2, &bResp2); err == nil && len(bResp2.Items) > 0 {
			return &bResp2.Items[0], nil
		}
	}

	return nil, fmt.Errorf("item not found")
}

func (p *MXPlayerProvider) extractPoster(imgInfo []mxImageInfo) string {
	// 1. Look for high quality 2:3 vertical portrait poster first
	for _, img := range imgInfo {
		if (img.Type == "portrait_large" || img.Type == "portrait" || strings.Contains(img.URL, "2x3")) && img.URL != "" {
			if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
				return img.URL
			}
			return p.imgURL + strings.TrimPrefix(img.URL, "/")
		}
	}
	// 2. Fallback to any valid image
	for _, img := range imgInfo {
		if img.URL != "" {
			if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
				return img.URL
			}
			return p.imgURL + strings.TrimPrefix(img.URL, "/")
		}
	}
	return ""
}

func (p *MXPlayerProvider) extractStreamURL(s *mxStream) string {
	if s == nil {
		return ""
	}
	// 1. ThirdParty HLS
	if s.ThirdParty != nil && s.ThirdParty.HlsURL != "" {
		return p.formatStreamURL(s.ThirdParty.HlsURL)
	}
	// 2. Direct HLS
	if s.Hls != nil {
		if s.Hls.High != "" {
			return p.formatStreamURL(s.Hls.High)
		}
		if s.Hls.Main != "" {
			return p.formatStreamURL(s.Hls.Main)
		}
		if s.Hls.Base != "" {
			return p.formatStreamURL(s.Hls.Base)
		}
	}
	// 3. Mxplay HLS
	if s.Mxplay != nil && s.Mxplay.Hls != nil {
		if s.Mxplay.Hls.High != "" {
			return p.formatStreamURL(s.Mxplay.Hls.High)
		}
		if s.Mxplay.Hls.Main != "" {
			return p.formatStreamURL(s.Mxplay.Hls.Main)
		}
	}
	// 4. Fallback: ThirdParty DASH
	if s.ThirdParty != nil && s.ThirdParty.DashURL != "" {
		return p.formatStreamURL(s.ThirdParty.DashURL)
	}
	return ""
}

func (p *MXPlayerProvider) formatStreamURL(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	return p.cdnURL + strings.TrimPrefix(raw, "/")
}

func (p *MXPlayerProvider) extractStreamSources(s *mxStream, videoHash string) []core.StreamSource {
	var sources []core.StreamSource
	addSrc := func(raw, quality string) {
		u := p.formatStreamURL(raw)
		if u != "" {
			sources = append(sources, core.StreamSource{
				Quality: quality,
				URL:     u,
				Type:    "hls",
				Headers: map[string]string{
					"User-Agent": mxDefaultUA,
					"Referer":    p.baseURL + "/",
				},
			})
		}
	}

	if s != nil {
		// 1. ThirdParty HLS
		if s.ThirdParty != nil && s.ThirdParty.HlsURL != "" {
			addSrc(s.ThirdParty.HlsURL, "1080p")
		}
		// 2. Direct HLS
		if s.Hls != nil {
			if s.Hls.High != "" {
				addSrc(s.Hls.High, "1080p")
			}
			if s.Hls.Main != "" {
				addSrc(s.Hls.Main, "720p")
			}
			if s.Hls.Base != "" {
				addSrc(s.Hls.Base, "480p")
			}
		}
		// 3. Mxplay HLS
		if s.Mxplay != nil && s.Mxplay.Hls != nil {
			if s.Mxplay.Hls.High != "" {
				addSrc(s.Mxplay.Hls.High, "1080p")
			}
			if s.Mxplay.Hls.Main != "" {
				addSrc(s.Mxplay.Hls.Main, "720p")
			}
		}
		// 4. Fallback: ThirdParty DASH
		if len(sources) == 0 && s.ThirdParty != nil && s.ThirdParty.DashURL != "" {
			addSrc(s.ThirdParty.DashURL, "1080p")
		}
	}

	// 5. If no stream object, but videoHash exists, construct direct CloudFront HLS URL
	if len(sources) == 0 && videoHash != "" {
		addSrc(fmt.Sprintf("https://d3sgzbosmwirao.cloudfront.net/video/%s/4/hls/h264_high.m3u8", videoHash), "1080p")
	}

	return sources
}

func (p *MXPlayerProvider) buildResolveResult(title string, sources []core.StreamSource) *core.ResolveResult {
	return &core.ResolveResult{
		Title:    title,
		Provider: p.Name(),
		Sources:  sources,
	}
}

func (p *MXPlayerProvider) getCache(id string) *mxItem {
	p.cacheMu.RLock()
	defer p.cacheMu.RUnlock()

	item, ok := p.cache[id]
	if !ok || time.Now().After(item.expiresAt) {
		return nil
	}
	return item.item
}

func (p *MXPlayerProvider) putCache(id string, it *mxItem, ttl time.Duration) {
	if id == "" || it == nil {
		return
	}
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	p.cache[id] = &mxCachedItem{
		item:      it,
		expiresAt: time.Now().Add(ttl),
	}
}
