package core

import "net/http"

const (
	// DefaultMainURL is the base URL configured for all four providers
	DefaultMainURL = "https://net52.cc"

	// UserVerURL is the userver handshake endpoint
	UserVerURL = "https://userver.net52.cc"

	// UA_A is the exact User-Agent from UtilsKt.smali for mobile requests and verification
	UA_A = "Mozilla/5.0 (Linux; Android 12; RMX2117 Build/SP1A.210812.016; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/147.0.7727.55 Mobile Safari/537.36 /OS.Gatu v3.0"

	// UA_MOB is an alias for UA_A used across mobile bypass and metadata requests
	UA_MOB = UA_A

	// UA_Browser is default: genuine Realme Narzo 30 Pro 5G (RMX2117)
	UA_Browser = "Mozilla/5.0 (Linux; Android 12; RMX2117 Build/SP1A.210812.016; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0"

	// UA_NewTV is the User-Agent during resolveApiUrl and NewTV player requests
	UA_NewTV = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:136.0) Gecko/20100101 Firefox/136.0 /OS.GatuNewTV v1.0"

	// UA_Playlist is the exact User-Agent from CNC Verse Mobile loadLinks matching sec-ch-ua v149
	UA_Playlist = "Mozilla/5.0 (Linux; Android 13; Pixel 5 Build/TQ3A.230901.001; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/149.0.7827.91 Mobile Safari/537.36 /OS.Gatu v3.0"

	// UA_PL is an alias for UA_Playlist
	UA_PL = UA_Playlist

	// UA_WIN is the Windows Chrome User-Agent used for desktop verify.php bypass
	UA_WIN = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36"
)

// GenuineDeviceUAs contains verified real-world device fingerprints (Realme & Xiaomi)
var GenuineDeviceUAs = []string{
	"Mozilla/5.0 (Linux; Android 12; RMX2117 Build/SP1A.210812.016; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0",
	"Mozilla/5.0 (Linux; Android 13; 22101316G Build/TP1A.220624.014; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0",
	"Mozilla/5.0 (Linux; Android 13; 2210132G Build/TKQ1.221114.001; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0",
	"Mozilla/5.0 (Linux; Android 14; RMX3708 Build/UKQ1.230924.001; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0",
	"Mozilla/5.0 (Linux; Android 13; 23013PC75G Build/TKQ1.221013.002; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.6778.200 Mobile Safari/537.36 /OS.Gatu v3.0",
}

// SetNewTvBaseHeaders applies headers for checknewtv.php resolution
func SetNewTvBaseHeaders(req *http.Request) {
	req.Header.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("Expires", "0")
	req.Header.Set("X-Requested-With", "NetmirrorNewTV v1.0")
	req.Header.Set("User-Agent", UA_NewTV)
	req.Header.Set("Accept", "application/json, text/plain, */*")
}

// SetDesktopVerifyHeaders sets headers for desktop POST /verify.php bypass
func SetDesktopVerifyHeaders(req *http.Request, mainURL string) {
	req.Header.Set("User-Agent", UA_WIN)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", mainURL)
	req.Header.Set("Referer", mainURL+"/")
}

// SetMobileHomeHeaders applies headers for Step 1 bypass (/mobile/home?app=1)
func SetMobileHomeHeaders(req *http.Request) {
	req.Header.Set("User-Agent", UA_A)
	req.Header.Set("X-Requested-With", "app.netmirror.netmirrornew")
}

// SetVerifyHeaders applies headers for Step 3 bypass (/mobile/verify2.php)
func SetVerifyHeaders(req *http.Request) {
	req.Header.Set("User-Agent", UA_A)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
}

// SetProviderHeaders applies default provider request headers (e.g. search, post)
func SetProviderHeaders(req *http.Request, referer string) {
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7")
	req.Header.Set("Accept-Language", "en-IN,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "max-age=0")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("sec-ch-ua", `"Not(A:Brand";v="8", "Chromium";v="144", "Android WebView";v="144"`)
	req.Header.Set("sec-ch-ua-mobile", "?1")
	req.Header.Set("sec-ch-ua-platform", `"Android"`)
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-User", "?1")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	req.Header.Set("User-Agent", UA_Browser)
	req.Header.Set("X-Requested-With", "app.netmirror.netmirrornew")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
}

// SetPlaylistHeaders applies the headers required for playlist fetching
func SetPlaylistHeaders(req *http.Request, mainURL string, cookieStr string) {
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en-IN,en-US;q=0.9,en;q=0.8")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Cookie", cookieStr)
	req.Header.Set("Referer", mainURL+"/mobile/home?app=1")
	req.Header.Set("sec-ch-ua", `"Android WebView";v="149", "Chromium";v="149", "Not)A;Brand";v="24"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Android"`)
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("User-Agent", UA_Playlist)
	req.Header.Set("X-Requested-With", "app.netmirror.netmirrornew")
}
