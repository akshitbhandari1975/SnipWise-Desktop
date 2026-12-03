package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthLimiterBlocksBurstsPerClientAndRefills(t *testing.T) {
	l := newAuthLimiter(3, 6) // 3 at once, then one every 10s
	clock := time.Unix(1_700_000_000, 0)
	l.now = func() time.Time { return clock }
	handler := l.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	call := func(addr string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 3; i++ {
		if code := call("203.0.113.5:4000"); code != http.StatusNoContent {
			t.Fatalf("attempt %d = %d", i, code)
		}
	}
	if code := call("203.0.113.5:4001"); code != http.StatusTooManyRequests {
		t.Fatalf("4th attempt = %d, want 429 (port must not matter)", code)
	}
	if code := call("198.51.100.9:4000"); code != http.StatusNoContent {
		t.Fatalf("another client = %d", code)
	}
	clock = clock.Add(10 * time.Second)
	if code := call("203.0.113.5:4000"); code != http.StatusNoContent {
		t.Fatalf("after refill = %d", code)
	}
}

func TestAuthLimiterTrustsOnlyTheConfiguredHeader(t *testing.T) {
	l := newAuthLimiter(1, 1)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := l.clientKey(req); got != "10.0.0.1" {
		t.Fatalf("untrusted header used: %s", got)
	}
	l.header = "Fly-Client-IP"
	req.Header.Set("Fly-Client-IP", "203.0.113.7")
	if got := l.clientKey(req); got != "203.0.113.7" {
		t.Fatalf("trusted header ignored: %s", got)
	}
}
