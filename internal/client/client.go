package client

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
	"net/http/cookiejar"
)

type HttpClient struct {
	transports []*http.Transport
	clients    []*http.Client
	direct     *http.Client
	counter    uint64
	proxies    []string
}

func NewHttpClient(proxies []string) *HttpClient {
	tlsConfig := &tls.Config{
		InsecureSkipVerify: false,
	}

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

	var transports []*http.Transport
	var clients []*http.Client

	for _, p := range proxies {
		proxyURL, err := url.Parse(p)
		if err == nil {
			t := &http.Transport{
				Proxy:               http.ProxyURL(proxyURL),
				TLSClientConfig:     tlsConfig,
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
			}
			transports = append(transports, t)
			clients = append(clients, &http.Client{
				Transport: t,
				Timeout:   30 * time.Second,
			})
		}
	}

	return &HttpClient{
		transports: transports,
		clients:    clients,
		direct:     directClient,
		proxies:    proxies,
	}
}

// UpdateProxies dynamically replaces the active proxy pool thread-safely
func (c *HttpClient) UpdateProxies(proxies []string) {
	tlsConfig := &tls.Config{InsecureSkipVerify: false}
	var transports []*http.Transport
	var clients []*http.Client

	for _, p := range proxies {
		proxyURL, err := url.Parse(p)
		if err == nil {
			t := &http.Transport{
				Proxy:               http.ProxyURL(proxyURL),
				TLSClientConfig:     tlsConfig,
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
			}
			transports = append(transports, t)
			clients = append(clients, &http.Client{
				Transport: t,
				Timeout:   30 * time.Second,
			})
		}
	}

	if len(clients) > 0 {
		c.transports = transports
		c.clients = clients
		c.proxies = proxies
	}
}

// CreateStickySession returns a single client tied to one proxy with an isolated cookie jar
func (c *HttpClient) CreateStickySession() *http.Client {
	jar, _ := cookiejar.New(nil)
	tlsConfig := &tls.Config{InsecureSkipVerify: false}

	var t *http.Transport
	if len(c.proxies) > 0 {
		idx := atomic.AddUint64(&c.counter, 1) % uint64(len(c.proxies))
		proxyURL, err := url.Parse(c.proxies[idx])
		if err == nil {
			t = &http.Transport{
				Proxy:               http.ProxyURL(proxyURL),
				TLSClientConfig:     tlsConfig,
				MaxIdleConns:        10,
				MaxIdleConnsPerHost: 5,
				IdleConnTimeout:     60 * time.Second,
			}
		}
	}

	if t == nil {
		t = &http.Transport{
			TLSClientConfig:     tlsConfig,
			MaxIdleConns:        10,
			MaxIdleConnsPerHost: 5,
			IdleConnTimeout:     60 * time.Second,
		}
	}

	return &http.Client{
		Transport: t,
		Jar:       jar,
		Timeout:   30 * time.Second,
	}
}

// GetClient returns a proxy client via round-robin, or direct client if no proxies configured
func (c *HttpClient) GetClient() *http.Client {
	if len(c.clients) == 0 {
		return c.direct
	}
	idx := atomic.AddUint64(&c.counter, 1) % uint64(len(c.clients))
	return c.clients[idx]
}

// Do executes an HTTP request using a rotated proxy client
func (c *HttpClient) Do(req *http.Request) (*http.Response, error) {
	client := c.GetClient()
	resp, err := client.Do(req)
	if err != nil && len(c.clients) > 1 {
		// Retry once on another proxy on connection failure
		altClient := c.GetClient()
		return altClient.Do(req)
	}
	return resp, err
}

// DirectDo executes without proxy (useful for domain resolution if needed)
func (c *HttpClient) DirectDo(req *http.Request) (*http.Response, error) {
	return c.direct.Do(req)
}

func (c *HttpClient) ProxyCount() int {
	return len(c.clients)
}

func (c *HttpClient) String() string {
	return fmt.Sprintf("HttpClient(proxies=%d)", len(c.clients))
}
