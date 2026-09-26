package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
)

var (
	traySplitRegex  = regexp.MustCompile(`(?i)<div[^>]*class=["'][^"']*(?:tray-container|top10)["']`)
	titleRegex      = regexp.MustCompile(`(?i)<h2[^>]*>(?:<a[^>]*>)?([^<]+)`)
	altTitleRegex   = regexp.MustCompile(`(?i)<span[^>]*class=["'][^"']*title[^"']*["'][^>]*>([^<]+)`)
	articleRegex    = regexp.MustCompile(`(?is)<article[^>]*>.*?</article>`)
	dataPostRegex   = regexp.MustCompile(`(?i)data-post=["']([^"']+)["']`)
	dataSrcRegex    = regexp.MustCompile(`(?i)data-src=["']([^"']+)["']`)
	articleNameRegex = regexp.MustCompile(`(?i)(?:alt|title)=["']([^"']+)["']`)
)

// FetchHomeFeed fetches the genuine upstream multi-category homepage feed for any provider.
func FetchHomeFeed(
	ctx context.Context,
	sessionMgr *client.SessionManager,
	mainURL, provName, ott, studio string,
) (*core.FeedResponse, error) {
	ps, cookieVal, err := sessionMgr.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire session cookie for feed: %w", err)
	}

	homeURL := fmt.Sprintf("%s/mobile/home?app=1", mainURL)
	req, err := http.NewRequestWithContext(ctx, "GET", homeURL, nil)
	if err != nil {
		return nil, err
	}

	cookieStr := BuildCookieString(cookieVal, ott, studio)
	req.Header.Set("Cookie", cookieStr)
	core.SetProviderHeaders(req, mainURL+"/home")
	req.Header.Set("User-Agent", core.UA_MOB)

	resp, err := ps.Do(req)
	if err != nil {
		return nil, fmt.Errorf("feed request failed on %s: %w", ps.Proxy(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return ParseHomeFeedHTML(string(body), provName, ott)
}

// ParseHomeFeedHTML parses raw netmirror /mobile/home HTML into structured categories.
func ParseHomeFeedHTML(htmlText, provName, ott string) (*core.FeedResponse, error) {
	chunks := traySplitRegex.Split(htmlText, -1)
	if len(chunks) <= 1 {
		return &core.FeedResponse{Provider: provName, Sections: nil}, nil
	}

	var sections []core.FeedSection
	seenIDs := make(map[string]bool)

	for _, chunk := range chunks[1:] {
		// Find Section Title
		var sectionTitle string
		if tMatch := titleRegex.FindStringSubmatch(chunk); len(tMatch) > 1 {
			sectionTitle = strings.TrimSpace(tMatch[1])
		} else if sMatch := altTitleRegex.FindStringSubmatch(chunk); len(sMatch) > 1 {
			sectionTitle = strings.TrimSpace(sMatch[1])
		}

		if sectionTitle == "" || strings.HasPrefix(sectionTitle, "+") {
			continue
		}

		// Clean up section title
		sectionTitle = strings.TrimSuffix(sectionTitle, ".")
		sectionTitle = strings.TrimSuffix(sectionTitle, ".y")
		sectionTitle = strings.TrimSpace(sectionTitle)

		articles := articleRegex.FindAllString(chunk, -1)
		var items []core.SearchItem

		for _, a := range articles {
			pMatch := dataPostRegex.FindStringSubmatch(a)
			if len(pMatch) < 2 {
				continue
			}
			pid := strings.TrimSpace(pMatch[1])
			if pid == "" {
				continue
			}

			// Extract poster URL
			posterURL := fmt.Sprintf("https://imgcdn.kim/poster/v/%s.jpg", pid)
			if sMatch := dataSrcRegex.FindStringSubmatch(a); len(sMatch) > 1 && strings.HasPrefix(sMatch[1], "http") {
				posterURL = strings.TrimSpace(sMatch[1])
			}

			// Extract title
			itemTitle := pid
			if nMatch := articleNameRegex.FindStringSubmatch(a); len(nMatch) > 1 {
				name := strings.TrimSpace(nMatch[1])
				if name != "" && !strings.EqualFold(name, "lazy") {
					itemTitle = name
				}
			}

			items = append(items, core.SearchItem{
				ID:        pid,
				Title:     itemTitle,
				Provider:  provName,
				Type:      "0",
				PosterURL: posterURL,
			})
			seenIDs[pid] = true
		}

		if len(items) > 0 {
			sections = append(sections, core.FeedSection{
				Title: sectionTitle,
				Items: items,
			})
		}
	}

	var featured *core.SearchItem
	if len(sections) > 0 && len(sections[0].Items) > 0 {
		featured = &sections[0].Items[0]
	}

	return &core.FeedResponse{
		Provider: provName,
		Featured: featured,
		Sections: sections,
	}, nil
}
