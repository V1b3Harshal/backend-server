package provider

import (
	"context"

	"cncverse-service/internal/client"
	"cncverse-service/internal/core"
)

// DisneyStudioProvider implements DisneyStudioProvider for CNC Verse Mobile
type DisneyStudioProvider struct {
	*BaseMirrorProvider
	studio string
}

func NewDisneyStudioProvider(
	studio, displayName, mainURL string, httpClient *client.HttpClient, session *client.SessionManager,
) *DisneyStudioProvider {
	base := NewBaseMirrorProvider(
		displayName,
		"hs",
		mainURL,
		"/mobile/hs/search.php?s=",
		"/mobile/hs/post.php?id=",
		"/mobile/hs/episodes.php?s=",
		"/mobile/hs/playlist.php?id=",
		"https://imgcdn.kim/hs/v/",
		httpClient,
		session,
	)
	base.studio = studio

	return &DisneyStudioProvider{
		BaseMirrorProvider: base,
		studio:             studio,
	}
}

func (p *DisneyStudioProvider) Studio() string {
	return p.studio
}

func (p *DisneyStudioProvider) GetDetails(ctx context.Context, id string) (*core.MediaDetails, error) {
	return p.BaseMirrorProvider.GetDetails(ctx, id)
}

func (p *DisneyStudioProvider) Resolve(ctx context.Context, id, title string) (*core.ResolveResult, error) {
	return p.BaseMirrorProvider.Resolve(ctx, id, title)
}

func (p *DisneyStudioProvider) GetFeed(ctx context.Context) (*core.FeedResponse, error) {
	return p.BaseMirrorProvider.GetFeed(ctx)
}
