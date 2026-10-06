package config

import (
	"os"
	"strings"
)

type Config struct {
	Port           string
	MainURL        string
	UserVerURL     string
	Proxies        []string
	WebshareTokens []string
	DebugUpstream  bool
	OriginSecret   string
	TMDBKey        string
	MXBaseURL      string
	MXApiURL       string
	MXCdnURL       string
	MXImgURL       string
}

func Load() *Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mainURL := os.Getenv("NETMIRROR_BASE_URL")
	if mainURL == "" {
		mainURL = "https://net52.cc"
	}
	mainURL = strings.TrimRight(mainURL, "/")

	userVerURL := os.Getenv("USERVER_URL")
	if userVerURL == "" {
		userVerURL = "https://userver.net52.cc"
	}
	userVerURL = strings.TrimRight(userVerURL, "/")

	var proxies []string
	rawProxies := os.Getenv("WEBSHARE_PROXIES")
	if rawProxies != "" {
		for _, p := range strings.Split(rawProxies, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				proxies = append(proxies, p)
			}
		}
	}

	var tokens []string
	rawTokens := os.Getenv("WEBSHARE_TOKENS")
	if rawTokens != "" {
		for _, t := range strings.Split(rawTokens, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				tokens = append(tokens, t)
			}
		}
	}

	debugUpstream := os.Getenv("DEBUG_UPSTREAM") == "true" || os.Getenv("CNC_DEBUG") == "1"

	originSecret := os.Getenv("CF_ORIGIN_SECRET")
	if originSecret == "" {
		originSecret = os.Getenv("ORIGIN_SECRET")
	}

	tmdbKey := os.Getenv("TMDB_KEY")
	if tmdbKey == "" {
		tmdbKey = os.Getenv("TMDB_API_KEY")
	}

	mxBaseURL := os.Getenv("MXPLAYER_BASE_URL")
	mxApiURL := os.Getenv("MXPLAYER_API_URL")
	mxCdnURL := os.Getenv("MXPLAYER_CDN_URL")
	mxImgURL := os.Getenv("MXPLAYER_IMG_URL")

	return &Config{
		Port:           port,
		MainURL:        mainURL,
		UserVerURL:     userVerURL,
		Proxies:        proxies,
		WebshareTokens: tokens,
		DebugUpstream:  debugUpstream,
		OriginSecret:   originSecret,
		TMDBKey:        tmdbKey,
		MXBaseURL:      mxBaseURL,
		MXApiURL:       mxApiURL,
		MXCdnURL:       mxCdnURL,
		MXImgURL:       mxImgURL,
	}
}
