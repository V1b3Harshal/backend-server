package client

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	mathrand "math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/core"
)

var addHashRegex = regexp.MustCompile(`(?i)<body[^>]*\sdata-addhash=["']([^"']+)["']`)

// SessionManager oversees session token lifecycles and provides class-matched
// credentials bound to pinned upstream proxy transports.
type SessionManager struct {
	httpClient *HttpClient
	mainURL    string
	userVerURL string

	mu          sync.RWMutex
	cookieValue string
	cookieTime  time.Time
	bypassLock  sync.Mutex
}

func NewSessionManager(httpClient *HttpClient, mainURL, userVerURL string) *SessionManager {
	return &SessionManager{
		httpClient: httpClient,
		mainURL:    mainURL,
		userVerURL: userVerURL,
	}
}

func generateUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40 // RFC 4122 v4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Acquire returns an active PinnedSession with an unexpired class-matched cookie.
// If the selected session fails bypass, it automatically tries other available sessions.
func (s *SessionManager) Acquire(ctx context.Context) (*PinnedSession, string, error) {
	allPinned := s.httpClient.AllPinned()
	if len(allPinned) == 0 {
		ps := s.httpClient.AcquirePinned()
		if ps.HasValidCookie(15 * time.Hour) {
			ck, _ := ps.Cookie()
			return ps, ck, nil
		}
		s.bypassLock.Lock()
		defer s.bypassLock.Unlock()
		if ps.HasValidCookie(15 * time.Hour) {
			ck, _ := ps.Cookie()
			return ps, ck, nil
		}
		cookie, err := s.executeBypass(ctx, ps)
		if err != nil {
			return ps, "", err
		}
		return ps, cookie, nil
	}

	// First check if any session already has a valid cookie
	for _, ps := range allPinned {
		if ps.HasValidCookie(15 * time.Hour) {
			ck, _ := ps.Cookie()
			return ps, ck, nil
		}
	}

	s.bypassLock.Lock()
	defer s.bypassLock.Unlock()

	// Re-check after lock
	for _, ps := range allPinned {
		if ps.HasValidCookie(15 * time.Hour) {
			ck, _ := ps.Cookie()
			return ps, ck, nil
		}
	}

	// Try acquiring via LRU, and fallback to other proxies if one fails (e.g. proxy bandwidth exhausted)
	var lastErr error
	maxAttempts := min(5, len(allPinned))
	for i := 0; i < maxAttempts; i++ {
		ps := s.httpClient.AcquirePinned()
		cookie, err := s.executeBypass(ctx, ps)
		if err == nil && cookie != "" {
			return ps, cookie, nil
		}
		lastErr = err
		log.Printf("[Session] Bypass failed on proxy %s: %v. Trying next proxy...", ps.Proxy(), err)
	}

	return nil, "", lastErr
}

// GetCookie satisfies the legacy cookie retrieval interface.
func (s *SessionManager) GetCookie(ctx context.Context) (string, error) {
	_, ck, err := s.Acquire(ctx)
	return ck, err
}

// InvalidateCookie clears all cached session cookies across the entire pool.
func (s *SessionManager) InvalidateCookie() {
	s.mu.Lock()
	s.cookieValue = ""
	s.cookieTime = time.Time{}
	s.mu.Unlock()

	for _, ps := range s.httpClient.AllPinned() {
		ps.InvalidateCookie()
	}
	if dp := s.httpClient.directPinned; dp != nil {
		dp.InvalidateCookie()
	}
	log.Println("[Session] All session credentials invalidated")
}

func (s *SessionManager) executeBypass(ctx context.Context, ps *PinnedSession) (string, error) {
	// Attempt desktop POST /verify.php primary bypass
	cookie, err := s.mintDesktopCookie(ctx, ps)
	if err == nil && cookie != "" {
		ps.SetCookie(cookie)
		s.mu.Lock()
		s.cookieValue = cookie
		s.cookieTime = time.Now()
		s.mu.Unlock()
		log.Printf("[Session] Desktop bypass successful on proxy %s, role: %s, cookie: %s...",
			ps.Proxy(), ps.Role(), cookie[:min(15, len(cookie))])
		return cookie, nil
	}

	log.Printf("[Session] Desktop bypass failed on %s (%v), attempting mobile fallback...", ps.Proxy(), err)

	// Fallback to mobile bypass
	cookie, err = s.mintMobileCookie(ctx, ps)
	if err == nil && cookie != "" {
		ps.SetCookie(cookie)
		s.mu.Lock()
		s.cookieValue = cookie
		s.cookieTime = time.Now()
		s.mu.Unlock()
		log.Printf("[Session] Mobile fallback bypass successful on proxy %s, role: %s, cookie: %s...",
			ps.Proxy(), ps.Role(), cookie[:min(15, len(cookie))])
		return cookie, nil
	}

	return "", fmt.Errorf("both desktop and mobile bypasses failed on proxy %s: %w", ps.Proxy(), err)
}

func (s *SessionManager) mintDesktopCookie(ctx context.Context, ps *PinnedSession) (string, error) {
	verifyURL := fmt.Sprintf("%s/verify.php", s.mainURL)
	formData := url.Values{}
	formData.Set("g-recaptcha-response", generateUUIDv4())

	req, err := http.NewRequestWithContext(ctx, "POST", verifyURL, strings.NewReader(formData.Encode()))
	if err != nil {
		return "", err
	}
	core.SetDesktopVerifyHeaders(req, s.mainURL)

	// Desktop verify.php returns 301 with Set-Cookie; redirects MUST NOT be followed
	noRedirectClient := &http.Client{
		Transport: ps.Client().Transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("POST /verify.php failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	// Scrape t_hash_t from Set-Cookie headers
	for _, h := range resp.Header.Values("Set-Cookie") {
		if idx := strings.Index(h, "t_hash_t="); idx != -1 {
			cookiePart := h[idx+len("t_hash_t="):]
			if endIdx := strings.Index(cookiePart, ";"); endIdx != -1 {
				cookiePart = cookiePart[:endIdx]
			}
			cookiePart = strings.TrimSpace(cookiePart)
			unescaped, err := url.QueryUnescape(cookiePart)
			if err == nil {
				cookiePart = unescaped
			}
			parts := strings.Split(cookiePart, "::")
			if len(parts) >= 4 {
				return cookiePart, nil
			}
		}
	}

	return "", fmt.Errorf("t_hash_t cookie not found in response (status: %d)", resp.StatusCode)
}

func (s *SessionManager) mintMobileCookie(ctx context.Context, ps *PinnedSession) (string, error) {
	// Step 1: GET /mobile/home?app=1
	homeURL := fmt.Sprintf("%s/mobile/home?app=1", s.mainURL)
	req1, err := http.NewRequestWithContext(ctx, "GET", homeURL, nil)
	if err != nil {
		return "", err
	}
	core.SetMobileHomeHeaders(req1)

	resp1, err := ps.Do(req1)
	if err != nil {
		return "", fmt.Errorf("step 1 failed: %w", err)
	}
	defer resp1.Body.Close()

	body1, err := io.ReadAll(resp1.Body)
	if err != nil {
		return "", fmt.Errorf("reading step 1 body failed: %w", err)
	}

	matches := addHashRegex.FindSubmatch(body1)
	if len(matches) < 2 {
		return "", errors.New("data-addhash attribute not found in mobile home body")
	}
	addhash := string(matches[1])

	// Step 2: GET userver handshake (log-only on error)
	userverURL := fmt.Sprintf("%s/?hee5=%s&a=y&t=%f", s.userVerURL, url.QueryEscape(addhash), mathrand.Float64())
	req2, err := http.NewRequestWithContext(ctx, "GET", userverURL, nil)
	if err == nil {
		req2.Header.Set("User-Agent", core.UA_A)
		if resp2, err2 := ps.Do(req2); err2 == nil {
			_ = resp2.Body.Close()
		}
	}

	// Step 3: Poll /mobile/verify2.php
	verifyURL := fmt.Sprintf("%s/mobile/verify2.php", s.mainURL)
	formData := url.Values{}
	formData.Set("verify", addhash)

	for attempt := 0; attempt <= 7; attempt++ {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(10 * time.Second):
		}

		req3, err := http.NewRequestWithContext(ctx, "POST", verifyURL, strings.NewReader(formData.Encode()))
		if err != nil {
			continue
		}
		core.SetVerifyHeaders(req3)

		resp3, err := ps.Do(req3)
		if err != nil {
			log.Printf("[Session] Step 3 poll %d failed: %v", attempt+1, err)
			continue
		}

		body3, _ := io.ReadAll(resp3.Body)
		resp3.Body.Close()
		bodyStr := string(body3)

		if strings.Contains(bodyStr, `"statusup":"All Done"`) {
			for _, c := range resp3.Cookies() {
				if c.Name == "t_hash_t" {
					val, _ := url.QueryUnescape(c.Value)
					return val, nil
				}
			}
			for _, h := range resp3.Header.Values("Set-Cookie") {
				if idx := strings.Index(h, "t_hash_t="); idx != -1 {
					part := h[idx+len("t_hash_t="):]
					if endIdx := strings.Index(part, ";"); endIdx != -1 {
						part = part[:endIdx]
					}
					val, _ := url.QueryUnescape(strings.TrimSpace(part))
					return val, nil
				}
			}
			return "", errors.New("mobile verify returned 'All Done' but no t_hash_t cookie")
		}
	}

	return "", errors.New("mobile verify maximum attempts exhausted without 'All Done'")
}

// Prime executes the mandatory priming hop (mobile search) on the same pinned proxy.
// This activates the session role upstream so player.php returns status:"ok".
func (s *SessionManager) Prime(ctx context.Context, ps *PinnedSession, ott string) error {
	if ps.IsPrimed(ott) {
		return nil
	}

	ck, ok := ps.Cookie()
	if !ok || ck == "" {
		return errors.New("cannot prime session without an active cookie")
	}

	searchPath := "/mobile/search.php"
	if ott == "hs" {
		searchPath = "/mobile/hs/search.php"
	} else if ott == "pv" {
		searchPath = "/mobile/pv/search.php"
	}
	primeURL := fmt.Sprintf("%s%s?s=alpha&t=%d", s.mainURL, searchPath, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, "GET", primeURL, nil)
	if err != nil {
		return err
	}

	cookieStr := fmt.Sprintf("t_hash_t=%s; hd=on; ott=%s", ck, ott)
	req.Header.Set("Cookie", cookieStr)
	req.Header.Set("Referer", s.mainURL+"/home")
	req.Header.Set("X-Requested-With", "NetmirrorNewTV v1.0")
	req.Header.Set("User-Agent", core.UA_NewTV)
	req.Header.Set("Ott", ott)
	req.Header.Set("Usertoken", ps.Usertoken())

	resp, err := ps.Do(req)
	if err != nil {
		return fmt.Errorf("priming hop failed on proxy %s: %w", ps.Proxy(), err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	ps.MarkPrimed(ott)
	log.Printf("[Session] Priming hop succeeded on proxy %s (ott=%s, role=%s)", ps.Proxy(), ott, ps.Role())
	return nil
}

// StartKeepAlive starts a background worker that refreshes cookies every 12 hours,
// updating each pinned session in place.
func (s *SessionManager) StartKeepAlive(ctx context.Context) {
	ticker := time.NewTicker(12 * time.Hour)
	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				log.Println("[SessionKeepAlive] Proactively refreshing pinned sessions...")
				sessions := s.httpClient.AllPinned()
				if len(sessions) == 0 && s.httpClient.directPinned != nil {
					sessions = []*PinnedSession{s.httpClient.directPinned}
				}
				for _, ps := range sessions {
					cookie, err := s.executeBypass(ctx, ps)
					if err != nil {
						log.Printf("[SessionKeepAlive] Refresh failed for proxy %s: %v", ps.Proxy(), err)
					} else {
						log.Printf("[SessionKeepAlive] Refreshed cookie for proxy %s (role: %s)", ps.Proxy(), ps.Role())
						_ = cookie
					}
				}
			}
		}
	}()
}
