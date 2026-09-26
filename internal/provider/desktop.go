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

type DesktopProvider struct {
	name       string
	ott        string
	mainURL    string
	searchPath string
	postPath   string
	epPath     string
	resolver   *client.DomainResolver
	client     *client.HttpClient
	session    *client.SessionManager
}

func NewDesktopProvider(
	name, ott, mainURL, searchPath, postPath, epPath string,
	resolver *client.DomainResolver, httpClient *client.HttpClient, session *client.SessionManager,
) *DesktopProvider {
	return &DesktopProvider{
		name:       name,
		ott:        ott,
		mainURL:    mainURL,
		searchPath: searchPath,
		postPath:   postPath,
		epPath:     epPath,
		resolver:   resolver,
		client:     httpClient,
		session:    session,
	}
}

func (p *DesktopProvider) Name() string { return p.name }
func (p *DesktopProvider) OTT() string  { return p.ott }

func (p *DesktopProvider) Search(ctx context.Context, query string) ([]core.SearchItem, error) {
	ps, cookieVal, err := p.session.Acquire(ctx)
	if err != nil {
		return nil, err
	}

	searchURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.searchPath, url.QueryEscape(query), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, "")
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := ps.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var searchData core.UpstreamSearchData
	if err := json.Unmarshal(body, &searchData); err != nil {
		return nil, fmt.Errorf("failed parsing search results: %w", err)
	}

	var items []core.SearchItem
	typeStr := strconv.Itoa(searchData.Type)
	for _, res := range searchData.SearchResult {
		items = append(items, core.SearchItem{
			ID:        res.ID,
			Title:     res.Title,
			Provider:  p.name,
			Type:      typeStr,
			PosterURL: fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", res.ID),
		})
	}
	return items, nil
}

func (p *DesktopProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	ps, cookieVal, err := p.session.Acquire(ctx)
	if err != nil {
		return nil, err
	}

	postURL := fmt.Sprintf("%s%s%s&t=%d", p.mainURL, p.postPath, url.QueryEscape(id), CurrentUnixTime())
	req, err := http.NewRequestWithContext(ctx, "GET", postURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, p.ott, "")
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, p.mainURL+"/home")

	resp, err := ps.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post details request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	bodyStr := string(body)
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

	return details, nil
}

// Resolve implements the genuine CNC Verse stream resolution via pinned proxy,
// priming search hop, and /newtv/player.php.
func (p *DesktopProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	return ResolveWithPinnedPipeline(ctx, p.session, p.resolver, p.mainURL, p.name, p.ott, id, title)
}

// GetFeed returns the live, dynamic homepage feed for this provider.
func (p *DesktopProvider) GetFeed(ctx context.Context) (*core.FeedResponse, error) {
	return FetchHomeFeed(ctx, p.session, p.mainURL, p.name, p.ott, "")
}
