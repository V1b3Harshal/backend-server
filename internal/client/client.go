package client

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sync"
	"time"
)

// HttpClient manages proxy connections, offering both direct execution and
// pinned sessions that lock an entire request chain to a single proxy.
type HttpClient struct {
	mu           sync.RWMutex
	direct       *http.Client
	proxies      []string
	pinnedPool   map[string]*PinnedSession
	directPinned *PinnedSession
}

func NewHttpClient(proxies []string) *HttpClient {
	tlsConfig := &tls.Config{InsecureSkipVerify: false}
	directTransport := &http.Transport{
		TLSClientConfig:     tlsConfig,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	directClient := &http.Client{
		Transport: directTransport,
		Timeout:   30 * time.Second,
	}
	directPinned, _ := newPinnedSession("")

	pool := make(map[string]*PinnedSession)
	var validProxies []string
	for _, p := range proxies {
		ps, err := newPinnedSession(p)
		if err == nil {
			pool[p] = ps
			validProxies = append(validProxies, p)
		}
	}

	return &HttpClient{
		direct:       directClient,
		proxies:      validProxies,
		pinnedPool:   pool,
		directPinned: directPinned,
	}
}

// UpdateProxies dynamically updates the proxy pool, preserving active pinned sessions for unchanged proxies.
func (c *HttpClient) UpdateProxies(proxies []string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	newPool := make(map[string]*PinnedSession)
	var newProxies []string

	for _, p := range proxies {
		if existing, ok := c.pinnedPool[p]; ok {
			newPool[p] = existing
			newProxies = append(newProxies, p)
			continue
		}
		ps, err := newPinnedSession(p)
		if err == nil {
			newPool[p] = ps
			newProxies = append(newProxies, p)
		}
	}

	c.pinnedPool = newPool
	c.proxies = newProxies
}

// AcquirePinned picks the least recently used pinned session across configured proxies.
// If no proxies are configured, it returns a direct (non-proxied) pinned session.
func (c *HttpClient) AcquirePinned() *PinnedSession {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.proxies) == 0 {
		return c.directPinned
	}

	var oldest *PinnedSession
	for _, p := range c.proxies {
		ps := c.pinnedPool[p]
		if ps == nil {
			continue
		}
		if oldest == nil || ps.LastUsed().Before(oldest.LastUsed()) {
			oldest = ps
		}
	}

	if oldest == nil {
		return c.directPinned
	}
	return oldest
}

// PinnedClient returns an http.Client pinned to the given proxy string.
// If proxy is empty, it returns the direct client.
func (c *HttpClient) PinnedClient(proxy string) *http.Client {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if proxy == "" {
		return c.direct
	}
	if ps, ok := c.pinnedPool[proxy]; ok {
		return ps.Client()
	}

	// Dynamic fallback
	ps, err := newPinnedSession(proxy)
	if err != nil {
		return c.direct
	}
	return ps.Client()
}

// GetPinned returns the PinnedSession for a specific proxy URL string.
func (c *HttpClient) GetPinned(proxy string) *PinnedSession {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if proxy == "" {
		return c.directPinned
	}
	return c.pinnedPool[proxy]
}

// AllPinned returns snapshots of all configured PinnedSessions.
func (c *HttpClient) AllPinned() []*PinnedSession {
	c.mu.RLock()
	defer c.mu.RUnlock()
	list := make([]*PinnedSession, 0, len(c.proxies))
	for _, p := range c.proxies {
		if ps, ok := c.pinnedPool[p]; ok {
			list = append(list, ps)
		}
	}
	return list
}

// CreateStickySession builds a standalone client pinned to a selected proxy with a fresh cookie jar.
func (c *HttpClient) CreateStickySession() *http.Client {
	ps := c.AcquirePinned()
	jar, _ := cookiejar.New(nil)
	pu := ps.Proxy()

	tlsConfig := &tls.Config{InsecureSkipVerify: false}
	var transport *http.Transport
	if pu != "" {
		parsed, _ := url.Parse(pu)
		transport = &http.Transport{
			Proxy:               http.ProxyURL(parsed),
			TLSClientConfig:    tlsConfig,
			MaxIdleConns:        10,
			MaxIdleConnsPerHost: 5,
			IdleConnTimeout:     60 * time.Second,
		}
	} else {
		transport = &http.Transport{
			TLSClientConfig:     tlsConfig,
			MaxIdleConns:        10,
			MaxIdleConnsPerHost: 5,
			IdleConnTimeout:     60 * time.Second,
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		Jar:       jar,
	}
}

// GetClient returns a client from an acquired pinned session.
func (c *HttpClient) GetClient() *http.Client {
	return c.AcquirePinned().Client()
}

// Do executes an HTTP request through a pinned proxy without cross-proxy retries.
func (c *HttpClient) Do(req *http.Request) (*http.Response, error) {
	return c.AcquirePinned().Do(req)
}

// DirectDo sends an HTTP request directly without proxying (for domain resolution).
func (c *HttpClient) DirectDo(req *http.Request) (*http.Response, error) {
	return c.direct.Do(req)
}

// ProxyCount returns the number of active configured proxies.
func (c *HttpClient) ProxyCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.proxies)
}

func (c *HttpClient) String() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return fmt.Sprintf("HttpClient(proxies=%d)", len(c.proxies))
}
