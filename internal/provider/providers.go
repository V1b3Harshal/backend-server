package provider

import (
	"cncverse-service/internal/client"
)

// NetflixProvider implements NetflixMirrorProvider from CNC Verse Mobile
type NetflixProvider struct {
	*BaseMirrorProvider
}

func NewNetflixProvider(mainURL string, httpClient *client.HttpClient, session *client.SessionManager) *NetflixProvider {
	base := NewBaseMirrorProvider(
		"NetflixM",
		"nf",
		mainURL,
		"/mobile/search.php?s=",
		"/mobile/post.php?id=",
		"/mobile/episodes.php?s=",
		"/mobile/playlist.php?id=",
		"https://imgcdn.kim/nf/v/200/",
		httpClient,
		session,
	)
	return &NetflixProvider{BaseMirrorProvider: base}
}

// HotStarProvider implements HotStarMirrorProvider from CNC Verse Mobile
type HotStarProvider struct {
	*BaseMirrorProvider
}

func NewHotStarProvider(mainURL string, httpClient *client.HttpClient, session *client.SessionManager) *HotStarProvider {
	base := NewBaseMirrorProvider(
		"HotstarM",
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
	return &HotStarProvider{BaseMirrorProvider: base}
}

// PrimeVideoProvider implements PrimeVideoMirrorProvider from CNC Verse Mobile
type PrimeVideoProvider struct {
	*BaseMirrorProvider
}

func NewPrimeVideoProvider(mainURL string, httpClient *client.HttpClient, session *client.SessionManager) *PrimeVideoProvider {
	base := NewBaseMirrorProvider(
		"PrimeVideoM",
		"pv",
		mainURL,
		"/mobile/pv/search.php?s=",
		"/mobile/pv/post.php?id=",
		"/mobile/pv/episodes.php?s=",
		"/mobile/pv/playlist.php?id=",
		"https://imgcdn.kim/pv/v/",
		httpClient,
		session,
	)
	return &PrimeVideoProvider{BaseMirrorProvider: base}
}
