package provider

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestMXPlayerProvider_SearchAndResolve(t *testing.T) {
	client := &http.Client{Timeout: 10 * time.Second}
	p := NewMXPlayerProvider(client, client, "", "", "", "")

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

	// Test Resolve Thappad
	thappadResults, err := p.Search(ctx, "Thappad")
	if err != nil || len(thappadResults) == 0 {
		t.Fatalf("Search Thappad failed: %v", err)
	}
	t.Logf("Found %d results for Thappad: ID=%s Title=%s", len(thappadResults), thappadResults[0].ID, thappadResults[0].Title)

	res, err := p.Resolve(ctx, thappadResults[0].ID, thappadResults[0].Title)
	if err != nil {
		t.Fatalf("Resolve Thappad failed: %v", err)
	}
	if len(res.Sources) == 0 || res.Sources[0].URL == "" {
		t.Fatalf("Expected valid stream source URL for Thappad, got %+v", res)
	}
	t.Logf("Resolved Thappad stream: Quality=%s URL=%s", res.Sources[0].Quality, res.Sources[0].URL)

	// Test GetFeed
	feed, err := p.GetFeed(ctx)
	if err != nil {
		t.Fatalf("GetFeed failed: %v", err)
	}
	t.Logf("GetFeed returned %d sections", len(feed.Sections))
	for _, sec := range feed.Sections {
		t.Logf("Feed Section: Title=%s, Items=%d", sec.Title, len(sec.Items))
	}
}

func TestResolveStandalone(t *testing.T) {
	p := NewMXPlayerProvider(nil, nil, "", "", "", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := p.Resolve(ctx, "01408e840738c64b487fe4bb6a6715ef", "Thappad")
	if err != nil {
		t.Fatalf("Resolve standalone failed: %v", err)
	}
	t.Logf("Resolved standalone: %+v", res)
}
