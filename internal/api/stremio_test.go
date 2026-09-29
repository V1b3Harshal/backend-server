package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
}
