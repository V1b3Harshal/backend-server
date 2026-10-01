package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"strings"
	"time"
)

const WebshareAPIURL = "https://proxy.webshare.io/api/v2/proxy/list/?mode=direct&page=1&page_size=25"

// DefaultWebshareTokens are verified accounts with active bandwidth
var DefaultWebshareTokens = []string{
	"clq112ubhda6pyk73zvbez2re0k7l10sv5jygkgn",
	"pafwr4muopu4i3uqm50hahag9vgyo01ok480b6ze",
	"zzgx11frw4x8qrbk0wjolzkk4knqni6x4o2fx53r",
	"1ioq1x9ruv2x3v50gwhesjyr30r2gixzwxxq6iim",
}

type WebshareProxyResponse struct {
	Count   int `json:"count"`
	Results []struct {
		ProxyAddress string `json:"proxy_address"`
		Port         int    `json:"port"`
		Username     string `json:"username"`
		Password     string `json:"password"`
		CountryCode  string `json:"country_code"`
		Valid        bool   `json:"valid"`
	} `json:"results"`
}

// FetchWebshareProxies calls the Webshare v2 API across all provided tokens and returns proxy URLs
func FetchWebshareProxies(ctx context.Context, tokens []string) ([]string, error) {
	if len(tokens) == 0 {
		tokens = DefaultWebshareTokens
	}

	var mu sync.Mutex
	var allProxies []string
	var wg sync.WaitGroup

	httpClient := &http.Client{
		Timeout: 10 * time.Second,
	}

	for _, token := range tokens {
		wg.Add(1)
		go func(t string) {
			defer wg.Done()

			req, err := http.NewRequestWithContext(ctx, "GET", WebshareAPIURL, nil)
			if err != nil {
				return
			}
			req.Header.Set("Authorization", "Token "+t)
			req.Header.Set("User-Agent", "CNCVerse-ProxyManager/1.0")

			resp, err := httpClient.Do(req)
			if err != nil {
				log.Printf("[Webshare] Token %s... fetch failed: %v", t[:8], err)
				return
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				log.Printf("[Webshare] Token %s... returned HTTP %d", t[:8], resp.StatusCode)
				return
			}

			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return
			}

			var result WebshareProxyResponse
			if err := json.Unmarshal(body, &result); err != nil {
				return
			}

			var accProxies []string
			var fallbackProxies []string
			for _, item := range result.Results {
				if item.Valid && item.ProxyAddress != "" && item.Port > 0 {
					proxyURL := fmt.Sprintf("http://%s:%s@%s:%d",
						item.Username, item.Password, item.ProxyAddress, item.Port)
					if strings.EqualFold(item.CountryCode, "US") {
						accProxies = append(accProxies, proxyURL)
					} else {
						fallbackProxies = append(fallbackProxies, proxyURL)
					}
				}
			}
			if len(accProxies) == 0 {
				accProxies = fallbackProxies
			}

			mu.Lock()
			allProxies = append(allProxies, accProxies...)
			mu.Unlock()

			log.Printf("[Webshare] Token %s... fetched %d active proxies", t[:8], len(accProxies))
		}(token)
	}

	wg.Wait()

	if len(allProxies) == 0 {
		return nil, fmt.Errorf("failed to fetch any valid proxies from %d Webshare accounts", len(tokens))
	}

	return allProxies, nil
}
