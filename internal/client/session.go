package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/core"
)

var (
	// Regex to extract data-addhash attribute from body tag
	addHashRegex = regexp.MustCompile(`(?i)<body[^>]*\sdata-addhash=["']([^"']+)["']`)
)

type SessionManager struct {
	httpClient *HttpClient
	mainURL    string
	userVerURL string

	mu           sync.RWMutex
	cookieValue  string
	cookieTime   time.Time
	bypassLock   sync.Mutex
	isBypassing  bool
}

func NewSessionManager(httpClient *HttpClient, mainURL, userVerURL string) *SessionManager {
	return &SessionManager{
		httpClient: httpClient,
		mainURL:    mainURL,
		userVerURL: userVerURL,
	}
}

// GetCookie returns valid t_hash_t cookie, triggering bypass if absent or expired (TTL: 15h)
func (s *SessionManager) GetCookie(ctx context.Context) (string, error) {
	s.mu.RLock()
	// TTL is 54_000_000 ms = 15 hours (from Mobile bytecode: 0x337f980)
	if s.cookieValue != "" && time.Since(s.cookieTime) < 15*time.Hour {
		cookie := s.cookieValue
		s.mu.RUnlock()
		return cookie, nil
	}
	s.mu.RUnlock()

	// Need to acquire bypass lock
	s.bypassLock.Lock()
	defer s.bypassLock.Unlock()

	// Double-check after lock
	s.mu.RLock()
	if s.cookieValue != "" && time.Since(s.cookieTime) < 15*time.Hour {
		cookie := s.cookieValue
		s.mu.RUnlock()
		return cookie, nil
	}
	s.mu.RUnlock()

	log.Printf("[Session] Cookie missing or expired (last: %v), executing Mobile bypass handshake...", s.cookieTime)
	bypassCtx, bypassCancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer bypassCancel()

	cookie, err := s.executeBypass(bypassCtx)
	if err != nil {
		return "", fmt.Errorf("bypass failed: %w", err)
	}

	s.mu.Lock()
	s.cookieValue = cookie
	s.cookieTime = time.Now()
	s.mu.Unlock()

	log.Printf("[Session] Bypass successful, acquired t_hash_t: %s", cookie)
	return cookie, nil
}

// InvalidateCookie clears cached session cookie so the next call forces a fresh bypass
func (s *SessionManager) InvalidateCookie() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cookieValue = ""
	s.cookieTime = time.Time{}
	log.Println("[Session] Session cookie explicitly invalidated")
}

// executeBypass implements the verbatim 3-step state machine from UtilsKt.bypass (Mobile generation)
func (s *SessionManager) executeBypass(ctx context.Context) (string, error) {
	// Step 1: GET $mainUrl/mobile/home?app=1
	// Upstream net52.cc assigns role suffixes in data-addhash:
	// ::su (super-user: unlocks post.php, episodes.php, and playlist.php)
	// ::bg (background/limited: only unlocks search and playlist, blocks post.php with 'Invalid User')
	// Try sticky sessions until we receive a privileged ::su addhash.
	var stickyClient *http.Client
	var addhash string

	for range 10 {
		sc := s.httpClient.CreateStickySession()
		homeURL := fmt.Sprintf("%s/mobile/home?app=1", s.mainURL)
		req1, err := http.NewRequestWithContext(ctx, "GET", homeURL, nil)
		if err != nil {
			return "", err
		}
		core.SetMobileHomeHeaders(req1)

		resp1, err := sc.Do(req1)
		if err != nil || resp1.StatusCode != http.StatusOK {
			if resp1 != nil {
				resp1.Body.Close()
			}
			continue
		}

		body1, err := io.ReadAll(resp1.Body)
		resp1.Body.Close()
		if err != nil {
			continue
		}

		matches := addHashRegex.FindSubmatch(body1)
		if len(matches) >= 2 {
			candidate := string(matches[1])
			stickyClient = sc
			addhash = candidate
			if strings.HasSuffix(candidate, "::su") {
				log.Printf("[Session] Step 1 OK: extracted privileged addhash = %s", addhash)
				break
			}
		}
	}

	if addhash == "" || stickyClient == nil {
		return "", errors.New("step 1 failed: data-addhash attribute not found in response HTML")
	}
	// Step 2: GET https://userver.net52.cc/?hee5=${addhash}&a=y&t=${Math.random()}
	randVal := rand.Float64()
	userverURL := fmt.Sprintf("%s/?hee5=%s&a=y&t=%f", s.userVerURL, url.QueryEscape(addhash), randVal)
	req2, err := http.NewRequestWithContext(ctx, "GET", userverURL, nil)
	if err != nil {
		return "", err
	}
	// Step 2 in Mobile bytecode uses nicehttp default headers (no custom headers)
	req2.Header.Set("User-Agent", core.UA_A)

	resp2, err := stickyClient.Do(req2)
	if err != nil {
		log.Printf("[Session] Step 2 warning: userver GET failed (%v), continuing to verify loop", err)
	} else {
		resp2.Body.Close()
		log.Printf("[Session] Step 2 OK: userver returned HTTP %d", resp2.StatusCode)
	}

	// Step 3: Polling Loop - POST $mainUrl/mobile/verify2.php
	// Per bytecode: initial delay 10s (0x2710 ms), loop count 0..7 (max 8 attempts)
	verifyURL := fmt.Sprintf("%s/mobile/verify2.php", s.mainURL)
	formData := url.Values{}
	formData.Set("verify", addhash)

	for attempt := 0; attempt <= 7; attempt++ {
		log.Printf("[Session] Step 3: delay 10s before verify poll %d/8...", attempt+1)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(10 * time.Second):
		}

		req3, err := http.NewRequestWithContext(ctx, "POST", verifyURL, strings.NewReader(formData.Encode()))
		if err != nil {
			return "", err
		}
		core.SetVerifyHeaders(req3)

		resp3, err := stickyClient.Do(req3)
		if err != nil {
			log.Printf("[Session] Step 3 poll %d failed: %v", attempt+1, err)
			continue
		}

		body3, _ := io.ReadAll(resp3.Body)
		resp3.Body.Close()

		bodyStr := string(body3)
		log.Printf("[Session] Step 3 poll %d HTTP %d, body: %s", attempt+1, resp3.StatusCode, bodyStr)

		// Check terminal condition: contains `"statusup":"All Done"`
		if strings.Contains(bodyStr, `"statusup":"All Done"`) {
			// Extract cookie "t_hash_t" from cookies or Set-Cookie header
			var cookieVal string
			for _, c := range resp3.Cookies() {
				if c.Name == "t_hash_t" {
					cookieVal = c.Value
					break
				}
			}
			if cookieVal == "" {
				// Parse Set-Cookie header manually if jar missed it
				sc := resp3.Header.Get("Set-Cookie")
				if strings.Contains(sc, "t_hash_t=") {
					parts := strings.Split(sc, "t_hash_t=")
					if len(parts) > 1 {
						cookieVal = strings.Split(parts[1], ";")[0]
					}
				}
			}

			if cookieVal != "" {
				return cookieVal, nil
			}
			return "", errors.New("verify status was 'All Done' but 't_hash_t' cookie was not provided in response")
		}
	}

	return "", errors.New("failed to verify cookie: maximum 8 attempts exhausted without 'All Done'")
}

// StartKeepAlive starts a background worker that refreshes the cookie every 12 hours
func (s *SessionManager) StartKeepAlive(ctx context.Context) {
	ticker := time.NewTicker(12 * time.Hour)
	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				log.Println("[SessionKeepAlive] Proactively refreshing netmirror cookie...")
				_, err := s.executeBypass(ctx)
				if err != nil {
					log.Printf("[SessionKeepAlive] Cookie refresh failed: %v", err)
				}
			}
		}
	}()
}
