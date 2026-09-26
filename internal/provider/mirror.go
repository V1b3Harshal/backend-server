package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
)

type BaseMirrorProvider struct {
	name       string
	ott        string
	studio     string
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
	ps, cookieVal, err := p.session.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get session cookie: %w", err)
	}

	searchURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.searchPath, url.QueryEscape(query), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, p.studio)
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := ps.Do(req)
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
		return nil, fmt.Errorf("failed to parse search JSON: %w", err)
	}

	var results []core.SearchItem
	typeStr := strconv.Itoa(data.Type)
	for _, item := range data.SearchResult {
		results = append(results, core.SearchItem{
			ID:        item.ID,
			Title:     item.Title,
			Provider:  p.name,
			Type:      typeStr,
			PosterURL: fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", item.ID),
		})
	}

	return results, nil
}

func (p *BaseMirrorProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	ps, cookieVal, err := p.session.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get session cookie: %w", err)
	}

	postURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.postPath, url.QueryEscape(id), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", postURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, p.studio)
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := ps.Do(req)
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
	if DebugLogUpstream() {
		log.Printf("[GetDetails] id: %s, post.php status: %d, body: %s", id, resp.StatusCode, bodyStr)
	} else {
		log.Printf("[GetDetails] id: %s, status: %d, bytes: %d", id, resp.StatusCode, len(body))
	}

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

	// Only populate episodes if upstream provides genuine episode items (Series only)
	for _, ep := range post.Episodes {
		if strings.TrimSpace(ep.ID) == "" {
			continue
		}
		sNum, eNum := ParseEpisodeNumbers(ep.Season, ep.Episode)
		details.Episodes = append(details.Episodes, core.MediaEpisode{
			ID:      ep.ID,
			Title:   ep.Title,
			Season:  sNum,
			Episode: eNum,
			Runtime: ep.Time,
		})
	}

	// Fetch additional seasons if available for series
	if len(post.Season) > 1 {
		for _, s := range post.Season {
			seasonID := s.ID
			if seasonID != "" && seasonID != id {
				seasonLabel := s.Season
				if seasonLabel == "" {
					seasonLabel = s.Name
				}
				p.fetchSeasonEpisodes(ctx, id, post.Title, seasonID, seasonLabel, details, ps, cookieStr)
			}
		}
	}

	return details, nil
}

func (p *BaseMirrorProvider) fetchSeasonEpisodes(
	ctx context.Context,
	showID, showTitle, seasonID, seasonName string,
	details *core.MediaDetails,
	ps *client.PinnedSession,
	cookieStr string,
) {
	epURL := fmt.Sprintf("%s%s%s&series=%s&t=%d&page=1",
		p.mainURL, p.epPath, url.QueryEscape(seasonID), url.QueryEscape(showID), CurrentUnixTime())

	req, err := http.NewRequestWithContext(ctx, "GET", epURL, nil)
	if err != nil {
		return
	}

	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := ps.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	var epData core.UpstreamEpisodesData
	if err := json.Unmarshal(body, &epData); err != nil {
		return
	}

	for _, ep := range epData.Episodes {
		if strings.TrimSpace(ep.ID) == "" {
			continue
		}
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

// Resolve executes the genuine stream pipeline via /newtv/player.php, replacing
// the dead upstream /mobile/hls/ placeholder gateway for all mobile providers.
func (p *BaseMirrorProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	return ResolveWithPinnedPipeline(ctx, p.session, nil, p.mainURL, p.name, p.ott, id, title)
}

// GetFeed returns the live, dynamic homepage feed for this provider.
func (p *BaseMirrorProvider) GetFeed(ctx context.Context) (*core.FeedResponse, error) {
	return FetchHomeFeed(ctx, p.session, p.mainURL, p.name, p.ott, p.studio)
}
