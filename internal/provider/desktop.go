package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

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
	// Desktop search uses standard mobile/search.php
	cookieVal, err := p.session.GetCookie(ctx)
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

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data core.UpstreamSearchData
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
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

func (p *DesktopProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	cookieVal, err := p.session.GetCookie(ctx)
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

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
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

// Resolve implements the exact CNC Verse Desktop /newtv/player.php pipeline
func (p *DesktopProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	apiBase, err := p.resolver.ResolveApiUrl(ctx)
	if err != nil {
		apiBase = "https://tv.imgcdn.kim"
	}

	playerURL := fmt.Sprintf("%s/newtv/player.php?id=%s", apiBase, url.QueryEscape(id))
	req, err := http.NewRequestWithContext(ctx, "GET", playerURL, nil)
	if err != nil {
		return nil, err
	}

	core.SetNewTvBaseHeaders(req)
	req.Header.Set("Ott", p.ott)
	req.Header.Set("Usertoken", "5b5dc5b4b392a15a1877518bb5575632::b0881b4d377ad6c15cafe38474b0d92b::1790264661::ni")

	resp, err := p.client.DirectDo(req)
	if err != nil {
		return nil, fmt.Errorf("desktop player request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var playerResp struct {
		Status    string `json:"status"`
		VideoLink string `json:"video_link"`
		Referer   string `json:"referer"`
		Title     string `json:"title"`
	}

	if err := json.Unmarshal(body, &playerResp); err != nil {
		return nil, fmt.Errorf("failed parsing desktop player response: %w", err)
	}

	if playerResp.VideoLink == "" {
		return nil, fmt.Errorf("desktop player returned no video_link: %s", string(body))
	}

	ref := playerResp.Referer
	if ref == "" {
		ref = "https://net52.cc"
	}

	headers := map[string]string{
		"Referer":    ref,
		"User-Agent": core.UA_NewTV,
		"Cookie":     "hd=on",
	}

	res := &core.ResolveResult{
		Title:    title,
		Provider: p.name,
		Sources: []core.StreamSource{
			{
				Quality: "1080p",
				URL:     playerResp.VideoLink,
				Type:    "hls",
				Headers: headers,
			},
		},
		Subtitles: []core.StreamSubtitle{},
	}

	return res, nil
}
