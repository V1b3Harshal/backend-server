package client

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// PinnedSession binds an upstream proxy, an isolated HTTP client with its own
// cookie jar, and the minted session cookie/role for that specific egress class.
type PinnedSession struct {
	proxy      string
	client     *http.Client
	mu         sync.RWMutex
	cookie     string
	role       string
	mintedAt   time.Time
	lastUsed   time.Time
	primedOtts map[string]bool
}

// NewOptimizedTransport creates a hardened HTTP transport with TCP keep-alives,
// connection pooling, HTTP/2 support (for direct connections), and bounded timeouts.
func NewOptimizedTransport(proxyURLStr string) (*http.Transport, error) {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tlsConfig := &tls.Config{InsecureSkipVerify: false}

	tr := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSClientConfig:       tlsConfig,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   50,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}

	if proxyURLStr != "" {
		pu, err := url.Parse(proxyURLStr)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL %q: %w", proxyURLStr, err)
		}
		tr.Proxy = http.ProxyURL(pu)
	} else {
		tr.ForceAttemptHTTP2 = true
	}

	return tr, nil
}

func newPinnedSession(proxyURLStr string) (*PinnedSession, error) {
	jar, _ := cookiejar.New(nil)
	transport, err := NewOptimizedTransport(proxyURLStr)
	if err != nil {
		return nil, err
	}

	return &PinnedSession{
		proxy: proxyURLStr,
		client: &http.Client{
			Transport: transport,
			Timeout:   35 * time.Second,
			Jar:       jar,
		},
		primedOtts: make(map[string]bool),
		lastUsed:   time.Now(),
	}, nil
}

// Proxy returns the proxy URL string (or empty for direct).
func (s *PinnedSession) Proxy() string {
	return s.proxy
}

// Client returns the underlying *http.Client pinned to this proxy.
func (s *PinnedSession) Client() *http.Client {
	return s.client
}

// Do executes an HTTP request pinned to this session's transport.
func (s *PinnedSession) Do(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.lastUsed = time.Now()
	s.mu.Unlock()
	return s.client.Do(req)
}

// HasValidCookie reports whether the session holds an unexpired cookie.
func (s *PinnedSession) HasValidCookie(ttl time.Duration) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cookie == "" {
		return false
	}
	return time.Since(s.mintedAt) < ttl
}

// Cookie returns the cached raw cookie value and whether it is present.
func (s *PinnedSession) Cookie() (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cookie, s.cookie != ""
}

// Role returns the role class parsed from the minted cookie (e.g. "bg", "su", "ni").
func (s *PinnedSession) Role() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.role
}

// Usertoken returns the 4-part usertoken preserving the minted role class.
func (s *PinnedSession) Usertoken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cookie == "" {
		return ""
	}
	parts := strings.Split(s.cookie, "::")
	if len(parts) >= 4 {
		return strings.Join(parts[:4], "::")
	}
	return s.cookie
}

// SetCookie stores the minted cookie and extracts the role class.
func (s *PinnedSession) SetCookie(ck string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cookie = ck
	s.mintedAt = time.Now()
	s.primedOtts = make(map[string]bool)

	parts := strings.Split(ck, "::")
	if len(parts) >= 4 {
		s.role = parts[3]
	} else {
		s.role = "unknown"
	}
}

// InvalidateCookie clears cached session credentials.
func (s *PinnedSession) InvalidateCookie() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cookie = ""
	s.role = ""
	s.mintedAt = time.Time{}
	s.primedOtts = make(map[string]bool)
}

// IsPrimed checks if this session was already primed for the given ott.
func (s *PinnedSession) IsPrimed(ott string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.primedOtts[ott]
}

// MarkPrimed records that priming succeeded for the given ott.
func (s *PinnedSession) MarkPrimed(ott string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.primedOtts[ott] = true
}

// LastUsed returns the timestamp of the last request dispatched via this session.
func (s *PinnedSession) LastUsed() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastUsed
}
