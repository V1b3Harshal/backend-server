package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
)

// DebugLogUpstream checks if upstream debug logging is active.
func DebugLogUpstream() bool {
	return os.Getenv("DEBUG_UPSTREAM") == "true" || os.Getenv("CNC_DEBUG") == "1"
}

// MasterVariant holds a parsed variant stream from the master playlist.
type MasterVariant struct {
	Quality    string
	Resolution string
	Bandwidth  string
	URL        string
}

// ParsedMaster holds the verified upstream master playlist and its constituents.
type ParsedMaster struct {
	RawBody     []byte
	Variants    []MasterVariant
	Subtitles   []core.StreamSubtitle
	AudioTracks []core.StreamAudioTrack
	PinnedPS    *client.PinnedSession
	FetchedAt   time.Time
}

// ResolveWithPinnedPipeline executes the verified upstream genuine playback pipeline:
// 1. Acquire pinned session (locking proxy + class role)
// 2. Mandatory priming hop (mobile search) on the same pinned proxy
// 3. Query /newtv/player.php on that same pinned proxy
// 4. Validate player response (status: ok, ?in= present, not in=unknown)
// 5. Fetch master playlist on that same pinned proxy and validate against placeholder patterns
// 6. On failure: invalidate and retry ONCE on the same proxy
// 7. Return genuine ResolveResult referencing backend HLS relay with multi-quality and multi-audio support.
func ResolveWithPinnedPipeline(
	ctx context.Context,
	sessionMgr *client.SessionManager,
	resolver *client.DomainResolver,
	mainURL, provName, ott, id, title string,
) (*core.ResolveResult, error) {
	parsedMaster, err := FetchGenuineMasterWithRetry(ctx, sessionMgr, resolver, mainURL, ott, id)
	if err != nil {
		return nil, err
	}

	var sources []core.StreamSource

	// 1. Adaptive Auto Stream (Master playlist containing all bitrates & audio tracks)
	sources = append(sources, core.StreamSource{
		Quality: "Auto",
		URL:     fmt.Sprintf("/v1/hls/playlist.m3u8?id=%s&provider=%s", url.QueryEscape(id), url.QueryEscape(provName)),
		Type:    "hls",
		Headers: map[string]string{
			"Referer":    "https://net52.cc",
			"User-Agent": core.UA_NewTV,
			"Cookie":     "hd=on",
		},
	})

	// 2. Explicit Quality Options (1080p, 720p, 480p)
	for _, v := range parsedMaster.Variants {
		sources = append(sources, core.StreamSource{
			Quality: v.Quality,
			URL:     fmt.Sprintf("/v1/hls/playlist.m3u8?id=%s&provider=%s&q=%s", url.QueryEscape(id), url.QueryEscape(provName), url.QueryEscape(v.Quality)),
			Type:    "hls",
			Headers: map[string]string{
				"Referer":    "https://net52.cc",
				"User-Agent": core.UA_NewTV,
				"Cookie":     "hd=on",
			},
		})
	}

	return &core.ResolveResult{
		Title:       title,
		Provider:    provName,
		Sources:     sources,
		Subtitles:   parsedMaster.Subtitles,
		AudioTracks: parsedMaster.AudioTracks,
	}, nil
}

// FetchGenuineMasterWithRetry resolves the master playlist on a pinned proxy with retry.
func FetchGenuineMasterWithRetry(
	ctx context.Context,
	sessionMgr *client.SessionManager,
	resolver *client.DomainResolver,
	mainURL, ott, id string,
) (*ParsedMaster, error) {
	ps, ck, err := sessionMgr.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire pinned session: %w", err)
	}

	// Attempt 1
	master, err := doResolveHop(ctx, sessionMgr, resolver, ps, mainURL, ott, id, ck)
	if err == nil {
		return master, nil
	}

	log.Printf("[StreamResolver] Attempt 1 failed for id=%s on proxy %s (%v). Invalidating and retrying once on same proxy...",
		id, ps.Proxy(), err)

	// Invalidate cookie on this session
	ps.InvalidateCookie()

	// Re-acquire fresh cookie on the same pinned proxy
	_, freshCk, err := sessionMgr.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed re-acquiring session on proxy %s: %w", ps.Proxy(), err)
	}

	// Attempt 2
	master2, err2 := doResolveHop(ctx, sessionMgr, resolver, ps, mainURL, ott, id, freshCk)
	if err2 != nil {
		return nil, fmt.Errorf("upstream resolve retry failed on proxy %s: %w", ps.Proxy(), err2)
	}

	return master2, nil
}

func doResolveHop(
	ctx context.Context,
	sessionMgr *client.SessionManager,
	resolver *client.DomainResolver,
	ps *client.PinnedSession,
	mainURL, ott, id, cookie string,
) (*ParsedMaster, error) {
	// Step 1: Prime session on this pinned proxy
	if err := sessionMgr.Prime(ctx, ps, ott); err != nil {
		log.Printf("[StreamResolver] Priming warning on %s: %v", ps.Proxy(), err)
	}

	// Step 2: Resolve API Base (DirectDo fallback to https://tv.imgcdn.kim)
	apiBase := "https://tv.imgcdn.kim"
	if resolver != nil {
		if resolved, err := resolver.ResolveApiUrl(ctx); err == nil && resolved != "" {
			apiBase = resolved
		}
	}

	// Step 3: Call player.php on pinned proxy
	playerURL := fmt.Sprintf("%s/newtv/player.php?id=%s", apiBase, url.QueryEscape(id))
	req, err := http.NewRequestWithContext(ctx, "GET", playerURL, nil)
	if err != nil {
		return nil, err
	}

	core.SetNewTvBaseHeaders(req)
	req.Header.Set("Ott", ott)
	req.Header.Set("Usertoken", ps.Usertoken())
	req.Header.Set("Cookie", fmt.Sprintf("t_hash_t=%s; hd=on; ott=%s", cookie, ott))

	resp, err := ps.Do(req)
	if err != nil {
		return nil, fmt.Errorf("player.php request failed: %w", err)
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
		return nil, fmt.Errorf("player.php non-JSON response (status %d): %s", resp.StatusCode, string(body))
	}
	log.Printf("[DEBUG] playerResp for id=%s ott=%s: %+v (raw: %s)", id, ott, playerResp, string(body))

	// Placeholder gate checks on player.php
	if playerResp.Status != "ok" {
		return nil, fmt.Errorf("player.php returned non-ok status: %q", playerResp.Status)
	}
	if playerResp.VideoLink == "" {
		return nil, errors.New("player.php returned empty video_link")
	}
	if !strings.Contains(playerResp.VideoLink, "?in=") {
		return nil, fmt.Errorf("player.php video_link missing ?in= token (decoy OTP): %s", playerResp.VideoLink)
	}
	if strings.Contains(playerResp.VideoLink, "in=unknown") {
		return nil, fmt.Errorf("player.php returned placeholder in=unknown link: %s", playerResp.VideoLink)
	}

	// Step 4: Fetch master playlist on pinned proxy
	mReq, err := http.NewRequestWithContext(ctx, "GET", playerResp.VideoLink, nil)
	if err != nil {
		return nil, err
	}
	ref := playerResp.Referer
	if ref == "" {
		ref = "https://net52.cc"
	}
	mReq.Header.Set("Referer", ref)
	mReq.Header.Set("User-Agent", core.UA_NewTV)
	mReq.Header.Set("Cookie", "hd=on")

	mResp, err := ps.Do(mReq)
	if err != nil {
		return nil, fmt.Errorf("master playlist request failed: %w", err)
	}
	defer mResp.Body.Close()

	mBody, err := io.ReadAll(mResp.Body)
	if err != nil {
		return nil, err
	}

	mBodyStr := string(mBody)
	log.Printf("[DEBUG] Raw master body (len %d) for id=%s ott=%s:\n%s", len(mBody), id, ott, mBodyStr)

	// Placeholder gate checks on master playlist
	if mResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("master playlist returned HTTP %d", mResp.StatusCode)
	}
	if !strings.HasPrefix(strings.TrimSpace(mBodyStr), "#EXTM3U") {
		return nil, fmt.Errorf("master playlist not valid HLS (body: %s)", mBodyStr[:min(100, len(mBodyStr))])
	}
	if strings.Contains(mBodyStr, "in=unknown") {
		return nil, errors.New("master playlist contains placeholder 'in=unknown'")
	}
	if strings.Contains(mBodyStr, "/files/220884/") {
		return nil, errors.New("master playlist contains placeholder asset id /files/220884/")
	}
	if strings.Contains(mBodyStr, "error: in") || strings.Contains(mBodyStr, "Only Valid Users Allowed") {
		return nil, errors.New("master playlist returned class-gate authorization error")
	}

	parsed, err := ParseMasterPlaylist(mBody, ps)
	if err != nil {
		return nil, err
	}
	if len(parsed.Variants) == 0 {
		return nil, errors.New("master playlist contains zero playable stream variants")
	}

	log.Printf("[StreamResolver] Genuine master verified for id=%s on proxy %s (role=%s, variants=%d, audios=%d)",
		id, ps.Proxy(), ps.Role(), len(parsed.Variants), len(parsed.AudioTracks))

	return parsed, nil
}

// ParseMasterPlaylist parses variants, subtitles, and audio tracks from the master m3u8 body.
// Strips \r from all lines before matching.
func ParseMasterPlaylist(body []byte, ps *client.PinnedSession) (*ParsedMaster, error) {
	clean := strings.ReplaceAll(string(body), "\r", "")
	lines := strings.Split(clean, "\n")

	var variants []MasterVariant
	var subs []core.StreamSubtitle
	var audios []core.StreamAudioTrack

	var currentRes, currentBw string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF:") {
			currentRes = ""
			currentBw = ""
			if idx := strings.Index(trimmed, "RESOLUTION="); idx != -1 {
				resPart := trimmed[idx+len("RESOLUTION="):]
				if comma := strings.Index(resPart, ","); comma != -1 {
					currentRes = resPart[:comma]
				} else {
					currentRes = resPart
				}
			}
			if idx := strings.Index(trimmed, "BANDWIDTH="); idx != -1 {
				bwPart := trimmed[idx+len("BANDWIDTH="):]
				if comma := strings.Index(bwPart, ","); comma != -1 {
					currentBw = bwPart[:comma]
				} else {
					currentBw = bwPart
				}
			}
			continue
		}

		// Extract Audio Tracks (#EXT-X-MEDIA:TYPE=AUDIO)
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:TYPE=AUDIO") {
			name := "Default"
			lang := "und"
			if idx := strings.Index(trimmed, `NAME="`); idx != -1 {
				p := trimmed[idx+len(`NAME="`):]
				if q := strings.Index(p, `"`); q != -1 {
					name = p[:q]
				}
			}
			if idx := strings.Index(trimmed, `LANGUAGE="`); idx != -1 {
				p := trimmed[idx+len(`LANGUAGE="`):]
				if q := strings.Index(p, `"`); q != -1 {
					lang = p[:q]
				}
			}
			audios = append(audios, core.StreamAudioTrack{
				Language: lang,
				Name:     name,
			})
			continue
		}

		// Extract Subtitles (#EXT-X-MEDIA:TYPE=SUBTITLES)
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:TYPE=SUBTITLES") {
			name := "English"
			lang := "en"
			var uri string
			if idx := strings.Index(trimmed, `NAME="`); idx != -1 {
				p := trimmed[idx+len(`NAME="`):]
				if q := strings.Index(p, `"`); q != -1 {
					name = p[:q]
				}
			}
			if idx := strings.Index(trimmed, `LANGUAGE="`); idx != -1 {
				p := trimmed[idx+len(`LANGUAGE="`):]
				if q := strings.Index(p, `"`); q != -1 {
					lang = p[:q]
				}
			}
			if idx := strings.Index(trimmed, `URI="`); idx != -1 {
				p := trimmed[idx+len(`URI="`):]
				if q := strings.Index(p, `"`); q != -1 {
					uri = p[:q]
				}
			}
			if uri != "" {
				subs = append(subs, core.StreamSubtitle{
					Language: lang,
					URL:      uri,
					Headers: map[string]string{
						"Referer": "https://net52.cc",
					},
				})
			}
			_ = name
			continue
		}

		if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
			quality := "auto"
			if strings.Contains(currentRes, "1920x1080") || strings.Contains(trimmed, "/1080p/") {
				quality = "1080p"
			} else if strings.Contains(currentRes, "1280x720") || strings.Contains(trimmed, "/720p/") {
				quality = "720p"
			} else if strings.Contains(currentRes, "854x480") || strings.Contains(trimmed, "/480p/") {
				quality = "480p"
			} else if currentRes != "" {
				quality = currentRes
			}

			variants = append(variants, MasterVariant{
				Quality:    quality,
				Resolution: currentRes,
				Bandwidth:  currentBw,
				URL:        trimmed,
			})
			currentRes = ""
			currentBw = ""
		}
	}

	return &ParsedMaster{
		RawBody:     body,
		Variants:    variants,
		Subtitles:   subs,
		AudioTracks: audios,
		PinnedPS:    ps,
		FetchedAt:   time.Now(),
	}, nil
}

// RewriteMasterPlaylist rewrites variant stream URIs and audio tracks to point back to the backend relay,
// filters to targetQuality if provided, and strips broken subtitle tracks that cause player 404 crashes.
func RewriteMasterPlaylist(master *ParsedMaster, selfBase, id, provKey string, targetQuality ...string) []byte {
	clean := strings.ReplaceAll(string(master.RawBody), "\r", "")
	lines := strings.Split(clean, "\n")
	var out []string
	var pendingStreamInf string

	tQuality := ""
	if len(targetQuality) > 0 {
		tQuality = strings.TrimSpace(targetQuality[0])
	}

	hasTargetQuality := false
	if tQuality != "" {
		for _, v := range master.Variants {
			if strings.EqualFold(v.Quality, tQuality) {
				hasTargetQuality = true
				break
			}
		}
	}

	audioUriRegex := regexp.MustCompile(`URI="([^"]+)"`)
	subtitlesAttrRegex := regexp.MustCompile(`,?SUBTITLES="[^"]*"`)

	hasDefaultAudio := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		// 1. Strip upstream subtitle tracks (which frequently 404 on upstream CDN)
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:TYPE=SUBTITLES") {
			continue
		}

		// 2. Rewrite upstream audio tracks to backend audio relay
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:TYPE=AUDIO") {
			if strings.Contains(trimmed, `DEFAULT=YES`) {
				if !hasDefaultAudio {
					hasDefaultAudio = true
				} else {
					trimmed = strings.Replace(trimmed, `DEFAULT=YES`, `DEFAULT=NO`, 1)
				}
			}
			m := audioUriRegex.FindStringSubmatch(trimmed)
			if len(m) > 1 {
				rawAudioURL := m[1]
				audioRelayURL := fmt.Sprintf("%s/v1/hls/audio.m3u8?id=%s&provider=%s&url=%s",
					selfBase, url.QueryEscape(id), url.QueryEscape(provKey), url.QueryEscape(rawAudioURL))
				trimmed = strings.Replace(trimmed, fmt.Sprintf(`URI="%s"`, rawAudioURL), fmt.Sprintf(`URI="%s"`, audioRelayURL), 1)
			}
			out = append(out, trimmed)
			continue
		}

		// 3. Clean STREAM-INF lines: strip SUBTITLES="subs" reference
		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF:") {
			cleaned := subtitlesAttrRegex.ReplaceAllString(trimmed, "")
			pendingStreamInf = cleaned
			continue
		}

		// 4. Video variant URL lines
		if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
			// Find matching variant quality
			quality := "1080p"
			for _, v := range master.Variants {
				if v.URL == trimmed {
					quality = v.Quality
					break
				}
			}
			// If targetQuality is specified and exists, keep only matching variant.
			// If targetQuality does not exist in master, retain the variants so playlist never has 0 streams.
			if hasTargetQuality && !strings.EqualFold(quality, tQuality) {
				pendingStreamInf = ""
				continue
			}

			if pendingStreamInf != "" {
				out = append(out, pendingStreamInf)
				pendingStreamInf = ""
			}

			rewritten := fmt.Sprintf("%s/v1/hls/playlist.m3u8?id=%s&provider=%s&q=%s&child=1",
				selfBase, url.QueryEscape(id), url.QueryEscape(provKey), url.QueryEscape(quality))
			out = append(out, rewritten)
			continue
		}

		out = append(out, line)
	}

	return []byte(strings.Join(out, "\n"))
}

// FetchAndRewriteChildPlaylist fetches the variant child playlist upstream using the pinned proxy
// and rewrites every relative .woff segment to an absolute CDN URL.
// FormatSegmentRelayURL formats a unique per-segment relay URL with .ts extension in the path,
// ensuring CDNs like Bunny CDN cache every segment in its own distinct path cache key.
func FormatSegmentRelayURL(relayBase, segURL string) string {
	if relayBase == "" {
		return segURL
	}
	u, err := url.Parse(segURL)
	if err != nil {
		if strings.Contains(relayBase, "?") {
			return relayBase + url.QueryEscape(segURL)
		}
		return fmt.Sprintf("%s?url=%s", strings.TrimSuffix(relayBase, "/"), url.QueryEscape(segURL))
	}

	cleanPath := strings.TrimPrefix(u.Path, "/")
	if strings.HasSuffix(cleanPath, ".jpg") || strings.HasSuffix(cleanPath, ".js") {
		cleanPath = cleanPath[:strings.LastIndex(cleanPath, ".")] + ".ts"
	} else if !strings.HasSuffix(cleanPath, ".ts") {
		cleanPath += ".ts"
	}

	base := strings.TrimSuffix(relayBase, "/")
	if strings.Contains(base, "?") {
		base = base[:strings.Index(base, "?")]
	}
	return fmt.Sprintf("%s/%s?url=%s", base, cleanPath, url.QueryEscape(segURL))
}

func FetchAndRewriteChildPlaylist(
	ctx context.Context,
	ps *client.PinnedSession,
	variantURL string,
	segmentRelayBase string,
) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", variantURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://net52.cc")
	req.Header.Set("User-Agent", core.UA_NewTV)
	req.Header.Set("Cookie", "hd=on")

	directClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := directClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		status := 0
		if resp != nil {
			status = resp.StatusCode
			resp.Body.Close()
		}
		log.Printf("[ChildFetch] Direct fetch failed for %s (status=%d, err=%v). Trying pinned proxy...", variantURL, status, err)
		if ps != nil {
			req2, err2 := http.NewRequestWithContext(ctx, "GET", variantURL, nil)
			if err2 == nil {
				req2.Header.Set("Referer", "https://net52.cc/")
				req2.Header.Set("User-Agent", core.UA_NewTV)
				req2.Header.Set("Cookie", "hd=on")
				resp, err = ps.Do(req2)
				if err != nil || (resp != nil && resp.StatusCode != http.StatusOK) {
					pStatus := 0
					if resp != nil {
						pStatus = resp.StatusCode
					}
					log.Printf("[ChildFetch] Pinned proxy fetch ALSO failed for %s (proxy=%s, status=%d, err=%v)", variantURL, ps.Proxy(), pStatus, err)
				}
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("child playlist request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("child playlist returned HTTP %d for URL %s (body: %s)", resp.StatusCode, variantURL, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	bodyStr := string(body)
	if strings.Contains(bodyStr, "error: in") || strings.Contains(bodyStr, "Only Valid Users Allowed") {
		return nil, errors.New("child playlist returned token mismatch error")
	}

	// Base CDN directory for relative segments
	// e.g. https://s22.freecdn40.top/files/82023350/1080p/
	lastSlash := strings.LastIndex(variantURL, "/")
	if lastSlash == -1 {
		return nil, fmt.Errorf("malformed variant URL: %s", variantURL)
	}
	cdnBaseDir := variantURL[:lastSlash+1]

	clean := strings.ReplaceAll(bodyStr, "\r", "")
	lines := strings.Split(clean, "\n")
	var out []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			out = append(out, line)
			continue
		}

		if !strings.HasPrefix(trimmed, "#") {
			// Segment line
			segURL := trimmed
			if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
				segURL = cdnBaseDir + trimmed
			}
			if segmentRelayBase != "" {
				out = append(out, FormatSegmentRelayURL(segmentRelayBase, segURL))
			} else {
				out = append(out, segURL)
			}
		} else {
			out = append(out, line)
		}
	}

	return []byte(strings.Join(out, "\n")), nil
}
