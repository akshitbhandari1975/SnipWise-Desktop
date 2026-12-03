package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/snipwise/api/internal/httpapi"
)

// get issues a GET and decodes a JSON body when there is one. A non-JSON body
// (chi's plain-text 404, for example) yields an empty map rather than a
// failure, so callers can assert on the status code alone.
func get(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

	body := map[string]string{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			// chi's own 404 is plain text, so a body that is not JSON is
			// expected for unknown routes. Callers assert on the status code
			// in that case rather than on a decoded map.
			t.Logf("GET %s returned a non-JSON body: %q", path, rec.Body.String())
		}
	}
	return rec, body
}

func TestHealthzIsAlwaysOK(t *testing.T) {
	h := httpapi.New(httpapi.Deps{})

	rec, body := get(t, h, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", rec.Code)
	}
	if body["status"] != "ok" {
		t.Fatalf("status = %q, want %q", body["status"], "ok")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want JSON", ct)
	}
}

// TestHealthzIgnoresDependencies is deliberate: liveness must not flap because
// Postgres is briefly unreachable, or the orchestrator will restart a process
// that is perfectly healthy.
func TestHealthzIgnoresDependencies(t *testing.T) {
	h := httpapi.New(httpapi.Deps{
		Readiness: func(context.Context) error { return errors.New("database is down") },
	})

	rec, _ := get(t, h, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200 even when dependencies are down", rec.Code)
	}
}

func TestReadyzReflectsDependencies(t *testing.T) {
	down := httpapi.New(httpapi.Deps{
		Readiness: func(context.Context) error { return errors.New("database is down") },
	})
	rec, body := get(t, down, "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz = %d, want 503", rec.Code)
	}
	if body["reason"] != "database is down" {
		t.Errorf("reason = %q, want the dependency error surfaced", body["reason"])
	}

	up := httpapi.New(httpapi.Deps{
		Readiness: func(context.Context) error { return nil },
	})
	if rec, _ := get(t, up, "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200", rec.Code)
	}
}

func TestVersion(t *testing.T) {
	h := httpapi.New(httpapi.Deps{Version: "1.2.3"})
	rec, body := get(t, h, "/version")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /version = %d, want 200", rec.Code)
	}
	if body["version"] != "1.2.3" {
		t.Fatalf("version = %q, want %q", body["version"], "1.2.3")
	}
}

// TestNoProductEndpointsYet pins the phase 0 surface. When auth and device
// endpoints land in phase 4 this test should be replaced by real ones, not
// deleted, so the diff that adds them is visible.
func TestNoProductEndpointsYet(t *testing.T) {
	h := httpapi.New(httpapi.Deps{})
	for _, path := range []string{"/v1/auth/login", "/v1/devices", "/v1/snips"} {
		rec, _ := get(t, h, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 until phase 4", path, rec.Code)
		}
	}
}
