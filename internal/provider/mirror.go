package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
)

type BaseMirrorProvider struct {
	name       string
	ott        string
	mainURL    string
	searchPath string
	postPath   string
	epPath     string
	plPath     string
	imgCdn     string
	client     *client.HttpClient
	session    *client.SessionManager
}

func NewBaseMirrorProvider(
	name, ott, mainURL, searchPath, postPath, epPath, plPath, imgCdn string,
	httpClient *client.HttpClient, session *client.SessionManager,
) *BaseMirrorProvider {
	return &BaseMirrorProvider{
		name:       name,
		ott:        ott,
		mainURL:    mainURL,
		searchPath: searchPath,
		postPath:   postPath,
		epPath:     epPath,
		plPath:     plPath,
		imgCdn:     imgCdn,
		client:     httpClient,
		session:    session,
	}
}

func (p *BaseMirrorProvider) Name() string { return p.name }
func (p *BaseMirrorProvider) OTT() string  { return p.ott }

func (p *BaseMirrorProvider) Search(ctx context.Context, query string) ([]core.SearchItem, error) {
	cookieVal, err := p.session.GetCookie(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get session cookie: %w", err)
	}

	searchURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.searchPath, url.QueryEscape(query), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, "")
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data core.UpstreamSearchData
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("failed parsing search JSON: %w", err)
	}

	var results []core.SearchItem
	for _, item := range data.SearchResult {
		poster := fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", item.ID)
		results = append(results, core.SearchItem{
			ID:        item.ID,
			Title:     item.Title,
			Provider:  p.name,
			Type:      "media",
			PosterURL: poster,
		})
	}

	return results, nil
}

func (p *BaseMirrorProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	cookieVal, err := p.session.GetCookie(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get session cookie: %w", err)
	}

	postURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.postPath, url.QueryEscape(id), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", postURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, "")
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post details request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("post details returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	bodyStr := string(body)
	log.Printf("[GetDetails] id: %s, post.php status: %d, body: %s", id, resp.StatusCode, bodyStr)
	if strings.Contains(bodyStr, "Invalid User") {
		log.Printf("[GetDetails] Stale/mismatched cookie detected, invalidating...")
		p.session.InvalidateCookie()
	}

	var post core.UpstreamPostData
	_ = json.Unmarshal(body, &post)

	if post.Title == "" {
		return &core.MediaDetails{
			ID:       id,
			Title:    id,
			Provider: p.name,
		}, nil
	}

	details := &core.MediaDetails{
		ID:       id,
		Title:    post.Title,
		Provider: p.name,
		Year:     post.Year,
		Plot:     post.Desc,
		Genre:    post.Genre,
	}

	for _, ep := range post.Episodes {
		sNum, eNum := ParseEpisodeNumbers(ep.Season, ep.Episode)
		details.Episodes = append(details.Episodes, core.MediaEpisode{
			ID:      ep.ID,
			Title:   ep.Title,
			Season:  sNum,
			Episode: eNum,
			Runtime: ep.Time,
		})
	}

	// Fetch seasons if present
	if len(post.Season) > 1 {
		for _, s := range post.Season {
			if s.ID != "" && s.ID != id {
				p.fetchSeasonEpisodes(ctx, id, post.Title, s.ID, cookieStr, details)
			}
		}
	} else if post.NextPageShow != nil && *post.NextPageShow == 1 && post.NextPageSeason != nil && *post.NextPageSeason != "" {
		p.fetchSeasonEpisodes(ctx, id, post.Title, *post.NextPageSeason, cookieStr, details)
	}

	return details, nil
}

func (p *BaseMirrorProvider) fetchSeasonEpisodes(
	ctx context.Context,
	seriesId string,
	title string,
	seasonId string,
	cookieStr string,
	details *core.MediaDetails,
) {
	epURL := fmt.Sprintf("%s%s%s&series=%s&t=%d&page=1",
		p.mainURL, p.epPath, url.QueryEscape(seasonId), url.QueryEscape(seriesId), CurrentUnixTime())

	req, err := http.NewRequestWithContext(ctx, "GET", epURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := p.client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return
	}

	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return
	}

	var epData core.UpstreamEpisodesData
	if err := json.Unmarshal(body, &epData); err != nil {
		return
	}

	for _, ep := range epData.Episodes {
		sNum, eNum := ParseEpisodeNumbers(ep.Season, ep.Episode)
		details.Episodes = append(details.Episodes, core.MediaEpisode{
			ID:      ep.ID,
			Title:   ep.Title,
			Season:  sNum,
			Episode: eNum,
			Runtime: ep.Time,
		})
	}
}

func (p *BaseMirrorProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	cookieVal, err := p.session.GetCookie(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get session cookie: %w", err)
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, "")
	playlistURL := fmt.Sprintf("%s%s%s&t=%s&tm=%d",
		p.mainURL, p.plPath, url.QueryEscape(id), url.QueryEscape(title), CurrentUnixTime())

	req, err := http.NewRequestWithContext(ctx, "GET", playlistURL, nil)
	if err != nil {
		return nil, err
	}
	core.SetPlaylistHeaders(req, p.mainURL, cookieStr)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("playlist request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("playlist returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	bodyStr := string(body)
	if strings.Contains(bodyStr, "in=unknown") || strings.Contains(bodyStr, "Invalid User") {
		log.Printf("[Resolve] 'in=unknown' or 'Invalid User' detected in playlist response, invalidating cookie...")
		p.session.InvalidateCookie()
	}

	var playlist []core.UpstreamPlayListItem
	if err := json.Unmarshal(body, &playlist); err != nil {
		var singleItem core.UpstreamPlayListItem
		if err2 := json.Unmarshal(body, &singleItem); err2 == nil && len(singleItem.Sources) > 0 {
			playlist = []core.UpstreamPlayListItem{singleItem}
		} else {
			return nil, fmt.Errorf("failed parsing playlist JSON: %w (body: %s)", err, string(body))
		}
	}

	headers := BuildPlaylistHeadersMap(cookieStr, p.mainURL)

	res := &core.ResolveResult{
		Title:     title,
		Provider:  p.name,
		Sources:   make([]core.StreamSource, 0),
		Subtitles: make([]core.StreamSubtitle, 0),
	}

	for _, item := range playlist {
		for _, s := range item.Sources {
			fileURL := s.File
			if strings.HasPrefix(fileURL, "/") {
				fileURL = p.mainURL + fileURL
			} else if !strings.HasPrefix(fileURL, "http://") && !strings.HasPrefix(fileURL, "https://") {
				fileURL = "https://" + fileURL
			}
			quality := ExtractQuality(fileURL)
			res.Sources = append(res.Sources, core.StreamSource{
				Quality: quality,
				URL:     fileURL,
				Type:    "hls",
				Headers: headers,
			})
		}

		for _, t := range item.Tracks {
			if strings.EqualFold(t.Kind, "captions") {
				cleanURL := strings.ReplaceAll(t.File, `\`, "")
				if !strings.HasPrefix(cleanURL, "http://") && !strings.HasPrefix(cleanURL, "https://") {
					cleanURL = "https:" + cleanURL
				}
				res.Subtitles = append(res.Subtitles, core.StreamSubtitle{
					Language: t.Label,
					URL:      cleanURL,
					Headers: map[string]string{
						"Referer": p.mainURL + "/",
					},
				})
			}
		}
	}

	return res, nil
}
