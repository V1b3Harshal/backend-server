package config

import (
	"os"
	"strings"
)

type Config struct {
	Port            string
	MainURL         string
	UserVerURL      string
	Proxies         []string
	WebshareTokens  []string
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

	return &Config{
		Port:           port,
		MainURL:        mainURL,
		UserVerURL:     userVerURL,
		Proxies:        proxies,
		WebshareTokens: tokens,
	}
}
