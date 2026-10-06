package provider

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestMXPlayerProvider_SearchAndResolve(t *testing.T) {
	client := &http.Client{Timeout: 10 * time.Second}
	p := NewMXPlayerProvider(client, "", "", "", "")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	results, err := p.Search(ctx, "Aashram")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("Expected search results for 'Aashram', got 0")
	}

	t.Logf("Found %d results for 'Aashram'. First item: ID=%s Title=%s Type=%s",
		len(results), results[0].ID, results[0].Title, results[0].Type)

	if results[0].PosterURL == "" {
		t.Errorf("Expected poster URL, got empty")
	}

	details, err := p.GetDetails(ctx, results[0].ID)
	if err != nil {
		t.Fatalf("GetDetails failed: %v", err)
	}
	t.Logf("Details for %s: Title=%s, Episodes=%d", results[0].ID, details.Title, len(details.Episodes))
}
