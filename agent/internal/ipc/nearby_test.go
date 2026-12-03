package ipc

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snipwise/agent/internal/store"
)

func TestNearbyControlsStayAuthenticatedAndValidateRequests(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("UI"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, filepath.Join(root, "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(db, &fakeRestorer{}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)
	s.baseURL = "http://127.0.0.1:12345"
	for _, test := range []struct {
		method, path, body, token, origin string
		want                              int
	}{
		{"GET", "/v1/nearby", "", "", "", 403},
		{"POST", "/v1/nearby/receive", "{}", "", "", 403},
		{"GET", "/v1/nearby", "", s.token, "https://evil.example", 403},
		{"GET", "/v1/nearby", "", s.token, s.baseURL, 200},
		{"POST", "/v1/nearby/confirm", `{"sessionId":"stale","accept":true}`, s.token, s.baseURL, 400},
		{"POST", "/v1/nearby/send", `{"snipId":"invalid","address":"8.8.8.8:80"}`, s.token, s.baseURL, 400},
		{"POST", "/v1/nearby/receive", `{"unknown":true}`, s.token, s.baseURL, 400},
		{"POST", "/v1/nearby/stop", "{}", s.token, s.baseURL, 200},
	} {
		req := httptest.NewRequest(test.method, s.baseURL+test.path, strings.NewReader(test.body))
		req.Header.Set("Authorization", "Bearer "+test.token)
		req.Header.Set("Origin", test.origin)
		result := httptest.NewRecorder()
		s.handler().ServeHTTP(result, req)
		if result.Code != test.want {
			t.Errorf("%s %s: got %d want %d", test.method, test.path, result.Code, test.want)
		}
	}
}
