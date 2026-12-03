package main

import (
	"net/url"
	"os"
	"strings"
)

// Release builds bake these in with -ldflags "-X main.releaseAPIURL=…", so a
// shipped SnipWise.exe needs no launcher script or local API. Google treats a
// Desktop OAuth client secret as non-confidential (the exchange is protected
// by PKCE and the loopback redirect); the database credential never ships.
var (
	releaseAPIURL             string
	releaseGoogleClientID     string
	releaseGoogleClientSecret string
	releaseUpdatePublicKey    string
	releaseUpdateFeedURL      string
	releaseLocalOnly          string
)

const localAPIURL = "http://127.0.0.1:8080"

// controlPlaneURL picks, in order: an explicit environment override, the
// release build's hosted API, then the owner-run local test API.
func controlPlaneURL() string {
	if releaseBuild {
		if releaseLocalOnly == "1" {
			return ""
		}
		return strings.TrimSpace(releaseAPIURL)
	}
	if value := strings.TrimSpace(os.Getenv("SNIPWISE_API_URL")); value != "" {
		return value
	}
	if value := strings.TrimSpace(releaseAPIURL); value != "" {
		return value
	}
	return localAPIURL
}

// usesLocalAPI reports whether the agent should start the bundled test API.
// A hosted control plane must never cause a local database connection.
func usesLocalAPI(apiURL string) bool {
	parsed, err := url.Parse(apiURL)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}
