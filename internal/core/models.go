package core

// Upstream entity types matching smali entities exactly
type UpstreamSearchResult struct {
	ID    string `json:"id"`
	Title string `json:"t"`
}

type UpstreamSearchData struct {
	Head         string                 `json:"head"`
	SearchResult []UpstreamSearchResult `json:"searchResult"`
	Type         int                    `json:"type"`
}

type UpstreamEpisode struct {
	ID       string `json:"id"`
	Title    string `json:"t"`
	Season   string `json:"s"`
	Episode  string `json:"ep"`
	Time     string `json:"time"`
	Complete string `json:"complate"`
}

type UpstreamSeason struct {
	ID     string `json:"id"`
	Season string `json:"s"`
	Name   string `json:"name"`
	Total  string `json:"ep"`
}

type UpstreamPostData struct {
	Title          string            `json:"title"`
	Year           string            `json:"year"`
	Runtime        string            `json:"runtime"`
	Desc           string            `json:"desc"`
	Cast           string            `json:"cast"`
	Director       string            `json:"director"`
	Genre          string            `json:"genre"`
	Match          string            `json:"match"`
	UA             string            `json:"ua"`
	Episodes       []UpstreamEpisode `json:"episodes"`
	Season         []UpstreamSeason  `json:"season"`
	NextPage       *int              `json:"nextPage"`
	NextPageSeason *string           `json:"nextPageSeason"`
	NextPageShow   *int              `json:"nextPageShow"`
}

type UpstreamEpisodesData struct {
	Episodes       []UpstreamEpisode `json:"episodes"`
	NextPage       int               `json:"nextPage"`
	NextPageSeason string            `json:"nextPageSeason"`
	NextPageShow   int               `json:"nextPageShow"`
}

type UpstreamSource struct {
	File  string `json:"file"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

type UpstreamTracks struct {
	File  string `json:"file"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type UpstreamPlayListItem struct {
	Title   string           `json:"title"`
	Image   string           `json:"image"`
	Image2  string           `json:"image2"`
	Sources []UpstreamSource `json:"sources"`
	Tracks  []UpstreamTracks `json:"tracks"`
}

type UpstreamNewTvTokenResponse struct {
	TokenHash string `json:"token_hash"`
}

// Public API Response Types

type SearchItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Provider  string `json:"provider"`
	Type      string `json:"type"`
	PosterURL string `json:"poster_url"`
}

type MediaEpisode struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Runtime string `json:"runtime,omitempty"`
}

type MediaDetails struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Provider  string         `json:"provider"`
	Year      string         `json:"year,omitempty"`
	Plot      string         `json:"plot,omitempty"`
	Genre     string         `json:"genre,omitempty"`
	PosterURL string         `json:"poster_url,omitempty"`
	Episodes  []MediaEpisode `json:"episodes,omitempty"`
}

type StreamSource struct {
	Quality string            `json:"quality"`
	URL     string            `json:"url"`
	Type    string            `json:"type"` // e.g. "hls"
	Headers map[string]string `json:"headers"`
}

type StreamSubtitle struct {
	Language string            `json:"language"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
}

type StreamAudioTrack struct {
	Language string `json:"language"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
}

type ResolveResult struct {
	Title       string             `json:"title"`
	Provider    string             `json:"provider"`
	Sources     []StreamSource     `json:"sources"`
	Subtitles   []StreamSubtitle   `json:"subtitles"`
	AudioTracks []StreamAudioTrack `json:"audio_tracks,omitempty"`
}

type OnlineSubtitleItem struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Name     string `json:"name"`
	URL      string `json:"url"`
}

// FeedSection represents a single dynamic category slider on the home feed
type FeedSection struct {
	Title string       `json:"title"`
	Items []SearchItem `json:"items"`
}

// FeedResponse is the complete live dynamic feed for a provider
type FeedResponse struct {
	Provider string        `json:"provider"`
	Featured *SearchItem   `json:"featured,omitempty"`
	Sections []FeedSection `json:"sections"`
}
