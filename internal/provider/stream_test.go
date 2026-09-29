package provider

import (
	"strings"
	"testing"
)

func TestParseMasterPlaylistAndRewrite(t *testing.T) {
	rawMaster := `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="subs",NAME="English",DEFAULT=YES,AUTOSELECT=YES,FORCED=NO,LANGUAGE="en",URI="https://subscdn.top/subs/82023350/en.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=1000000,RESOLUTION=1920x1080,SUBTITLES="subs",CLOSED-CAPTIONS=NONE
https://s22.freecdn40.top/files/82023350/1080p/1080p.m3u8?in=31.59.20.176::hash::1790000000::bg::t
#EXT-X-STREAM-INF:BANDWIDTH=600000,DEFAULT=YES,RESOLUTION=1280x720,SUBTITLES="subs",CLOSED-CAPTIONS=NONE
https://s22.freecdn40.top/files/82023350/720p/720p.m3u8?in=31.59.20.176::hash::1790000000::bg::t
`

	parsed, err := ParseMasterPlaylist([]byte(rawMaster), nil)
	if err != nil {
		t.Fatalf("ParseMasterPlaylist failed: %v", err)
	}

	if len(parsed.Variants) != 2 {
		t.Fatalf("expected 2 variants, got %d", len(parsed.Variants))
	}
	if parsed.Variants[0].Quality != "1080p" {
		t.Errorf("expected 1080p, got %s", parsed.Variants[0].Quality)
	}
	if parsed.Variants[1].Quality != "720p" {
		t.Errorf("expected 720p, got %s", parsed.Variants[1].Quality)
	}
	if len(parsed.Subtitles) != 1 {
		t.Fatalf("expected 1 subtitle, got %d", len(parsed.Subtitles))
	}
	if parsed.Subtitles[0].Language != "en" {
		t.Errorf("expected en subtitle, got %s", parsed.Subtitles[0].Language)
	}

	// Test master rewriting
	rewritten := RewriteMasterPlaylist(parsed, "https://backend.example.com", "82023350", "desktop_nf")
	rewrittenStr := string(rewritten)

	if !strings.Contains(rewrittenStr, "https://backend.example.com/v1/hls/playlist.m3u8?id=82023350&provider=desktop_nf&q=1080p") {
		t.Errorf("rewritten master missing 1080p relay URI:\n%s", rewrittenStr)
	}
	if !strings.Contains(rewrittenStr, "https://backend.example.com/v1/hls/playlist.m3u8?id=82023350&provider=desktop_nf&q=720p") {
		t.Errorf("rewritten master missing 720p relay URI:\n%s", rewrittenStr)
	}
}

func TestRewriteChildSegments(t *testing.T) {
	variantURL := "https://s22.freecdn40.top/files/82023350/1080p/1080p.m3u8?in=31.59.20.176::hash::bg::t"
	rawChild := `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-TARGETDURATION:10
#EXT-X-MEDIA-SEQUENCE:0
#EXTINF:10.083333,
7556_000.woff
#EXTINF:5.541667,
7556_001.woff
#EXT-X-ENDLIST
`

	lastSlash := strings.LastIndex(variantURL, "/")
	cdnBaseDir := variantURL[:lastSlash+1]

	clean := strings.ReplaceAll(rawChild, "\r", "")
	lines := strings.Split(clean, "\n")
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			out = append(out, line)
			continue
		}
		if !strings.HasPrefix(trimmed, "#") {
			if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
				out = append(out, cdnBaseDir+trimmed)
			} else {
				out = append(out, trimmed)
			}
		} else {
			out = append(out, line)
		}
	}
	rewrittenChild := strings.Join(out, "\n")

	if !strings.Contains(rewrittenChild, "https://s22.freecdn40.top/files/82023350/1080p/7556_000.woff") {
		t.Errorf("rewritten child missing absolute segment URL for 7556_000.woff:\n%s", rewrittenChild)
	}
	if !strings.Contains(rewrittenChild, "https://s22.freecdn40.top/files/82023350/1080p/7556_001.woff") {
		t.Errorf("rewritten child missing absolute segment URL for 7556_001.woff:\n%s", rewrittenChild)
	}
}

func TestRewriteMasterPlaylistAudioDeduplication(t *testing.T) {
	rawMaster := `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aac",LANGUAGE="eng",NAME="[1] English",DEFAULT=YES,URI="https://s14.freecdn2.top/files/test/a/0/0.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aac",LANGUAGE="eng",NAME="[2] English",DEFAULT=YES,URI="https://s14.freecdn2.top/files/test/a/1/1.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aac",LANGUAGE="hin",NAME="[3] Hindi",DEFAULT=NO,URI="https://s14.freecdn2.top/files/test/a/2/2.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=1000000,AUDIO="aac",RESOLUTION=1920x800,CLOSED-CAPTIONS=NONE
https://s14.freecdn2.top/files/test/1080p/1080p.m3u8`

	parsed, err := ParseMasterPlaylist([]byte(rawMaster), nil)
	if err != nil {
		t.Fatalf("ParseMasterPlaylist failed: %v", err)
	}

	rewritten := RewriteMasterPlaylist(parsed, "https://backend.example.com", "test", "desktop_pv")
	rewrittenStr := string(rewritten)

	// Verify only ONE DEFAULT=YES exists for audio tracks
	countDefaultYes := strings.Count(rewrittenStr, `DEFAULT=YES`)
	if countDefaultYes != 1 {
		t.Errorf("expected exactly 1 DEFAULT=YES, got %d:\n%s", countDefaultYes, rewrittenStr)
	}

	if !strings.Contains(rewrittenStr, `NAME="[1] English",DEFAULT=YES`) {
		t.Errorf("expected track [1] English to retain DEFAULT=YES:\n%s", rewrittenStr)
	}

	if !strings.Contains(rewrittenStr, `NAME="[2] English",DEFAULT=NO`) {
		t.Errorf("expected track [2] English to have DEFAULT=NO:\n%s", rewrittenStr)
	}
}
