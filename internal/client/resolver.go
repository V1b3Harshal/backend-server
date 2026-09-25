package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"cncverse-service/internal/core"
)

type DomainResolver struct {
	httpClient *HttpClient
	mu         sync.RWMutex
	cachedURL  string
	cachedTime time.Time
}

func NewDomainResolver(httpClient *HttpClient) *DomainResolver {
	return &DomainResolver{
		httpClient: httpClient,
	}
}

// ResolveApiUrl implements UtilsKt.resolveApiUrl with 24-hour cache TTL
func (r *DomainResolver) ResolveApiUrl(ctx context.Context) (string, error) {
	r.mu.RLock()
	// TTL is 86_400_000 ms = 24 hours (0x5265c00 ms)
	if r.cachedURL != "" && time.Since(r.cachedTime) < 24*time.Hour {
		u := r.cachedURL
		r.mu.RUnlock()
		return u, nil
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.cachedURL != "" && time.Since(r.cachedTime) < 24*time.Hour {
		return r.cachedURL, nil
	}

	domains := core.DecodeDomains()
	for _, domain := range domains {
		checkURL := fmt.Sprintf("%s/checknewtv.php", domain)
		req, err := http.NewRequestWithContext(ctx, "GET", checkURL, nil)
		if err != nil {
			continue
		}
		core.SetNewTvBaseHeaders(req)

		resp, err := r.httpClient.DirectDo(req)
		if err != nil {
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}

		var tokenResp core.UpstreamNewTvTokenResponse
		if err := json.Unmarshal(body, &tokenResp); err != nil {
			continue
		}

		if tokenResp.TokenHash != "" {
			decodedBytes, err := base64.StdEncoding.DecodeString(tokenResp.TokenHash)
			if err == nil {
				resolved := strings.TrimRight(string(decodedBytes), "/")
				log.Printf("[DomainResolver] Successfully resolved API Base via %s -> %s", domain, resolved)
				r.cachedURL = resolved
				r.cachedTime = time.Now()
				return resolved, nil
			}
		}
	}

	return "", errors.New("failed to resolve NewTV API base URL across all 26 domains")
}
