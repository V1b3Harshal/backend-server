package provider

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cncverse-service/internal/core"
)

type Provider interface {
	Name() string
	OTT() string
	Search(ctx context.Context, query string) ([]core.SearchItem, error)
	GetDetails(ctx context.Context, id string) (*core.MediaDetails, error)
	Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error)
	GetFeed(ctx context.Context) (*core.FeedResponse, error)
}

// BuildCookieString constructs the upstream standard cookie string with t_hash_t and hd=on
func BuildCookieString(tHash, ott, studio string) string {
	parts := []string{
		fmt.Sprintf("t_hash_t=%s", tHash),
		"hd=on",
		fmt.Sprintf("ott=%s", ott),
	}
	if studio != "" {
		parts = append(parts, fmt.Sprintf("studio=%s", studio))
	}
	return strings.Join(parts, "; ")
}

// BuildPlaylistHeadersMap constructs the exact header map passed to ExtractorLink in CS3
func BuildPlaylistHeadersMap(cookieStr, mainURL string) map[string]string {
	return map[string]string{
		"Accept":             "*/*",
		"Accept-Language":    "en-IN,en-US;q=0.9,en;q=0.8",
		"Connection":         "keep-alive",
		"Cookie":             cookieStr,
		"Referer":            mainURL + "/mobile/home?app=1",
		"sec-ch-ua":          `"Android WebView";v="149", "Chromium";v="149", "Not)A;Brand";v="24"`,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Android"`,
		"Sec-Fetch-Dest":     "empty",
		"Sec-Fetch-Mode":     "cors",
		"Sec-Fetch-Site":     "same-origin",
		"User-Agent":         core.UA_Playlist,
		"X-Requested-With":   "app.netmirror.netmirrornew",
	}
}

// ExtractQuality derives the resolution from a video URL parameter (e.g. q=1080p -> 1080p)
func ExtractQuality(fileURL string) string {
	u, err := url.Parse(fileURL)
	if err == nil {
		q := u.Query().Get("q")
		if q != "" {
			return q
		}
	}
	idx := strings.Index(fileURL, "q=")
	if idx != -1 {
		part := fileURL[idx+2:]
		end := strings.IndexAny(part, "&/?# ")
		if end != -1 {
			return part[:end]
		}
		return part
	}
	return "auto"
}

// ParseEpisodeNumbers extracts season and episode integers from upstream strings
func ParseEpisodeNumbers(sStr, epStr string) (int, int) {
	sClean := strings.TrimPrefix(strings.TrimSpace(sStr), "S")
	epClean := strings.TrimPrefix(strings.TrimSpace(epStr), "E")

	season, err := strconv.Atoi(sClean)
	if err != nil {
		season = 1
	}

	episode, err := strconv.Atoi(epClean)
	if err != nil {
		episode = 1
	}

	return season, episode
}

// CurrentUnixTime returns the current timestamp upstream expects (APIHolder.getUnixTime)
func CurrentUnixTime() int64 {
	return time.Now().UnixMilli()
}
