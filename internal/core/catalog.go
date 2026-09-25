package core

import (
	"encoding/base64"
	"strings"
)

// NewTvDomainsEncoded contains the exact 26 base64-encoded domains from UtilsKt.newTvDomains
var NewTvDomainsEncoded = []string{
	"aHR0cHM6Ly9tb2JpbGVkZXRlY3QuYXBw",
	"aHR0cHM6Ly9tb2JpbGVkZXRlY3RzLmNvbQ==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LmFydA==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LmNj",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LmNsaWNr",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0Lmluaw==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LmxpdmU=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnBybw==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnNob3A=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnNpdGU=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnNwYWNl",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnN0b3Jl",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0LnZpcA==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0Lndpa2k=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0Lnh5eg==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5hcnQ=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5jYw==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5pbmZv",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5pbms=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5saXZl",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5wcm8=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy5zdG9yZQ==",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy50b3A=",
	"aHR0cHM6Ly9tb2JpZGV0ZWN0cy54eXo=",
}

// DecodeDomains decodes the base64 catalog and strips trailing slashes
func DecodeDomains() []string {
	var domains []string
	for _, enc := range NewTvDomainsEncoded {
		data, err := base64.StdEncoding.DecodeString(enc)
		if err == nil {
			domains = append(domains, strings.TrimRight(string(data), "/"))
		}
	}
	return domains
}
