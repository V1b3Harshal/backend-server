package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cncverse-service/internal/provider"
)

func TestStremioManifestAndCatalogs(t *testing.T) {
	s := &Server{
		cache: make(map[string]cacheEntry),
	}

	// 1. Test Manifest
	req := httptest.NewRequest("GET", "/manifest.json", nil)
	w := httptest.NewRecorder()
	s.HandleStremioManifest(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var manifest StremioManifest
	if err := json.Unmarshal(w.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("failed to parse manifest: %v", err)
	}

	if len(manifest.Catalogs) < 10 {
		t.Fatalf("expected at least 10 catalogs, got %d", len(manifest.Catalogs))
	}

	// Verify Netflix, Prime, Hotstar catalogs exist
	foundNetflix := false
	foundPrime := false
	foundHotstar := false
	for _, cat := range manifest.Catalogs {
		if cat.ID == "netflix" {
			foundNetflix = true
		}
		if cat.ID == "prime" {
			foundPrime = true
		}
		if cat.ID == "hotstar" {
			foundHotstar = true
		}
	}
	if !foundNetflix || !foundPrime || !foundHotstar {
		t.Fatalf("expected netflix, prime, and hotstar catalogs in manifest")
	}

	// 2. Test Catalog Route Parsing
	catReq := httptest.NewRequest("GET", "/catalog/movie/top.json", nil)
	catW := httptest.NewRecorder()
	s.HandleStremioCatalog(catW, catReq)
	if catW.Code != http.StatusOK {
		t.Fatalf("catalog endpoint failed with status %d", catW.Code)
	}

	// 3. Test Curated Bollywood & Korean Fallbacks
	bwReq := httptest.NewRequest("GET", "/catalog/movie/bollywood.json", nil)
	bwW := httptest.NewRecorder()
	s.HandleStremioCatalog(bwW, bwReq)
	if bwW.Code != http.StatusOK {
		t.Fatalf("bollywood catalog failed with status %d", bwW.Code)
	}
	var bwResp StremioCatalogResponse
	if err := json.Unmarshal(bwW.Body.Bytes(), &bwResp); err != nil || len(bwResp.Metas) == 0 {
		t.Fatalf("expected bollywood metas to be populated, got: %v", bwResp.Metas)
	}

	krReq := httptest.NewRequest("GET", "/catalog/series/korean.json", nil)
	krW := httptest.NewRecorder()
	s.HandleStremioCatalog(krW, krReq)
	if krW.Code != http.StatusOK {
		t.Fatalf("korean series catalog failed with status %d", krW.Code)
	}
	var krResp StremioCatalogResponse
	if err := json.Unmarshal(krW.Body.Bytes(), &krResp); err != nil || len(krResp.Metas) == 0 {
		t.Fatalf("expected korean metas to be populated, got: %v", krResp.Metas)
	}

	// 4. Test MXPlayer Catalog
	mxProvider := provider.NewMXPlayerProvider(nil, nil, "", "", "", "")
	s.providers = map[string]provider.Provider{
		"desktop_mx": mxProvider,
		"mx":         mxProvider,
	}
	mxReq := httptest.NewRequest("GET", "/catalog/series/mx_shows.json", nil)
	mxW := httptest.NewRecorder()
	s.HandleStremioCatalog(mxW, mxReq)
	if mxW.Code != http.StatusOK {
		t.Fatalf("mx_shows catalog failed with status %d", mxW.Code)
	}
	var mxResp StremioCatalogResponse
	if err := json.Unmarshal(mxW.Body.Bytes(), &mxResp); err != nil {
		t.Fatalf("expected valid mx_shows catalog response, got: %v", err)
	}
	t.Logf("mx_shows series catalog returned %d metas", len(mxResp.Metas))

	mxMoviesReq := httptest.NewRequest("GET", "/catalog/movie/mx_movies.json", nil)
	mxMoviesW := httptest.NewRecorder()
	s.HandleStremioCatalog(mxMoviesW, mxMoviesReq)
	var mxMoviesResp StremioCatalogResponse
	if err := json.Unmarshal(mxMoviesW.Body.Bytes(), &mxMoviesResp); err == nil {
		t.Logf("mx_movies catalog returned %d metas", len(mxMoviesResp.Metas))
	}

	// 6. Test Stream resolution for Thappad on MXPlayer
	streamReq := httptest.NewRequest("GET", "/stream/movie/tt10964430.json", nil)
	streamW := httptest.NewRecorder()
	s.HandleStremioStream(streamW, streamReq)
	if streamW.Code != http.StatusOK {
		t.Fatalf("stream endpoint failed with status %d", streamW.Code)
	}
	var strmResp StremioStreamsResponse
	if err := json.Unmarshal(streamW.Body.Bytes(), &strmResp); err != nil {
		t.Fatalf("failed to decode streams: %v", err)
	}
	t.Logf("Streams returned for Thappad: %d", len(strmResp.Streams))
	foundMX := false
	for _, st := range strmResp.Streams {
		t.Logf("Stream: %s -> %s", st.Name, st.URL)
		if strings.Contains(st.Name, "MX") || st.SourceName == "MXPlayer CDN" {
			foundMX = true
		}
	}
	if !foundMX {
		t.Fatalf("expected MXPlayer stream to be resolved for Thappad")
	}
}
