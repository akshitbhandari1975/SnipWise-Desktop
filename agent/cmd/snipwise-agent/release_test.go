package main

import "testing"

func TestControlPlaneURLPrefersEnvThenReleaseThenLocal(t *testing.T) {
	saved := releaseAPIURL
	defer func() { releaseAPIURL = saved }()
	t.Setenv("SNIPWISE_API_URL", "")
	releaseAPIURL = ""
	if releaseBuild {
		if got := controlPlaneURL(); got != "" {
			t.Fatalf("release without configured URL = %q", got)
		}
		releaseAPIURL = "https://api.snipwise.app"
		t.Setenv("SNIPWISE_API_URL", "http://localhost:9000")
		if got := controlPlaneURL(); got != releaseAPIURL || usesLocalAPI(got) {
			t.Fatalf("public build URL override = %q", got)
		}
		return
	}
	if got := controlPlaneURL(); got != localAPIURL || !usesLocalAPI(got) {
		t.Fatalf("default = %s", got)
	}
	releaseAPIURL = "https://api.snipwise.app"
	if got := controlPlaneURL(); got != "https://api.snipwise.app" || usesLocalAPI(got) {
		t.Fatalf("release = %s", got)
	}
	t.Setenv("SNIPWISE_API_URL", "http://localhost:9000")
	if got := controlPlaneURL(); got != "http://localhost:9000" || !usesLocalAPI(got) {
		t.Fatalf("override = %s", got)
	}
}
