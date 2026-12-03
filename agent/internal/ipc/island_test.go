package ipc

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/store"
	"github.com/snipwise/pkg/snipmodel"
)

func TestIslandControlsRequireOriginTokenAndKnownAction(t *testing.T) {
	s := &Server{token: "private", baseURL: "http://127.0.0.1:1234"}
	var called string
	s.SetIslandControls(func(action string) { called = action })
	for _, test := range []struct {
		action, token, origin string
		want                  int
	}{
		{"open", "", s.baseURL, 403},
		{"open", s.token, "https://outside.example", 403},
		{"unknown", s.token, s.baseURL, 404},
		{"open", s.token, s.baseURL, 204},
		{"preview", s.token, s.baseURL, 204},
		{"close", s.token, s.baseURL, 204},
	} {
		called = ""
		request := httptest.NewRequest("POST", s.baseURL+"/v1/island/"+test.action, strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer "+test.token)
		request.Header.Set("Origin", test.origin)
		result := httptest.NewRecorder()
		s.handler().ServeHTTP(result, request)
		if result.Code != test.want {
			t.Fatalf("%s: got %d want %d", test.action, result.Code, test.want)
		}
		if test.want == 204 && called != test.action {
			t.Fatal("action not dispatched")
		}
		if test.want != 204 && called != "" {
			t.Fatal("untrusted action dispatched")
		}
	}
}

func TestIslandUsesItsOwnConversionAndDragWindow(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("UI"), 0600); err != nil {
		t.Fatal(err)
	}
	local, err := store.Open(ctx, filepath.Join(root, "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	id := uuid.New()
	now := time.Now()
	if err = local.SaveCaptured(ctx, snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeText, Title: "Fixture", Content: "Fixture", ContentHash: "sha256:fixture", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	s, err := New(local, &fakeRestorer{}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)
	s.baseURL = "http://127.0.0.1:1234"
	converted, dragged, handle := "", "", ""
	s.SetOpenIslandConversion(func(value string) { converted = value })
	s.SetSnipDrag(func(_ uuid.UUID, surface string) error { dragged = surface; return nil })
	s.SetDragHandle(func(surface, id string, x, y, width, height float64) error { handle = surface; return nil }, nil)
	for _, call := range []struct{ path, body string }{
		{"/v1/open-conversion/" + id.String() + "?surface=island", "{}"},
		{"/v1/snips/" + id.String() + "/drag?surface=island", "{}"},
		{"/v1/drag-handle", `{"surface":"island","id":"` + id.String() + `","x":10,"y":20,"width":100,"height":60}`},
	} {
		request := httptest.NewRequest("POST", s.baseURL+call.path, strings.NewReader(call.body))
		request.Header.Set("Origin", s.baseURL)
		request.Header.Set("Authorization", "Bearer "+s.token)
		result := httptest.NewRecorder()
		s.handler().ServeHTTP(result, request)
		if result.Code < 200 || result.Code >= 300 {
			t.Fatal(call.path, result.Code, result.Body.String())
		}
	}
	if converted != id.String() || dragged != "island" || handle != "island" {
		t.Fatal("island actions routed to the wrong window")
	}
	s.DisableNearby()
	request := httptest.NewRequest("GET", s.baseURL+"/v1/nearby", nil)
	request.Header.Set("Origin", s.baseURL)
	request.Header.Set("Authorization", "Bearer "+s.token)
	result := httptest.NewRecorder()
	s.handler().ServeHTTP(result, request)
	if result.Code != 503 {
		t.Fatal("release still exposes Nearby service")
	}
}
