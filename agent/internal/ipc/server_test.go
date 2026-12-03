package ipc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/store"
	"github.com/snipwise/pkg/snipmodel"
)

type fakeRestorer struct{ restored uuid.UUID }

func (f *fakeRestorer) RestoreSnip(_ context.Context, id uuid.UUID) error {
	f.restored = id
	return nil
}

func TestPrivateBridgeReadsAndMutatesLocalLibrary(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<!doctype html><title>SnipWise</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, filepath.Join(root, "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	content := "a local clipboard item"
	hash := sha256.Sum256([]byte(content))
	id := uuid.New()
	now := time.Now().UTC()
	if err := db.SaveCaptured(ctx, snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeText, Title: "Local", Content: content, ContentHash: hex.EncodeToString(hash[:]), CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	restorer := new(fakeRestorer)
	server, err := New(db, restorer, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Close(ctx)
	openedDashboard := false
	server.SetOpenDashboard(func() { openedDashboard = true })
	var copiedPNG []byte
	server.SetImageWriter(func(_ context.Context, png []byte) error { copiedPNG = append([]byte(nil), png...); return nil })
	var copiedText string
	server.SetTextWriter(func(_ context.Context, value string) error { copiedText = value; return nil })

	call := func(path, method, body, origin, token string) (int, string) {
		t.Helper()
		request, err := http.NewRequest(method, server.URL()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			request.Header.Set("Origin", origin)
		} else {
			request.Header.Set("Referer", server.URL()+"/?surface=shelf")
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(data)
	}
	var dragMu sync.Mutex
	var dragSurface string
	server.SetSnipDrag(func(gotID uuid.UUID, surface string) error {
		if gotID != id {
			t.Errorf("dragged id = %s, want %s", gotID, id)
		}
		dragMu.Lock()
		dragSurface = surface
		dragMu.Unlock()
		return nil
	})
	status, _ := call("/v1/snips/"+id.String()+"/drag?surface=shelf", "POST", "{}", server.URL(), server.Token())
	dragMu.Lock()
	gotSurface := dragSurface
	dragMu.Unlock()
	if status != http.StatusAccepted || gotSurface != "shelf" {
		t.Fatalf("shelf drag: status=%d surface=%q", status, gotSurface)
	}
	status, _ = call("/v1/snips/"+id.String()+"/drag?surface=dashboard", "POST", "{}", server.URL(), server.Token())
	dragMu.Lock()
	gotSurface = dragSurface
	dragMu.Unlock()
	if status != http.StatusAccepted || gotSurface != "dashboard" {
		t.Fatalf("dashboard drag: status=%d surface=%q", status, gotSurface)
	}
	if status, _ := call("/v1/snips/"+id.String()+"/drag?surface=unknown", "POST", "{}", server.URL(), server.Token()); status != http.StatusBadRequest {
		t.Fatalf("unknown drag surface: status=%d", status)
	}
	if status, _ := call("/v1/library", "GET", "", server.URL(), "wrong"); status != http.StatusForbidden {
		t.Fatalf("wrong token: %d", status)
	}
	if status, _ := call("/v1/library", "GET", "", "http://evil.invalid", server.Token()); status != http.StatusForbidden {
		t.Fatalf("wrong origin: %d", status)
	}
	if status, _ := call("/v1/update/install", "POST", "{}", server.URL(), server.Token()); status != http.StatusConflict {
		t.Fatalf("install without staged update: %d", status)
	}
	updateRequested := false
	server.SetUpdateControls(func() string { return "0.2.2" }, func() bool { updateRequested = true; return true })
	if status, body := call("/v1/update", "GET", "", server.URL(), server.Token()); status != http.StatusOK || !strings.Contains(body, `"version":"0.2.2"`) {
		t.Fatalf("update status: %d %s", status, body)
	}
	if status, _ := call("/v1/update/install", "POST", "{}", server.URL(), "wrong"); status != http.StatusForbidden || updateRequested {
		t.Fatalf("unauthorized update install: status=%d requested=%t", status, updateRequested)
	}
	if status, _ := call("/v1/update/install", "POST", "{}", server.URL(), server.Token()); status != http.StatusNoContent || !updateRequested {
		t.Fatalf("verified update install: status=%d requested=%t", status, updateRequested)
	}
	if status, body := call("/v1/library", "GET", "", "", server.Token()); status != 200 || !strings.Contains(body, content) {
		t.Fatalf("library: %d %s", status, body)
	}
	activeShortcut := "Ctrl+Shift+V"
	startupEnabled := true
	server.SetSettingsControls(func(shortcut string) (string, error) {
		activeShortcut = shortcut
		return shortcut, nil
	}, func() string { return activeShortcut }, func(enabled bool) error { startupEnabled = enabled; return nil })
	if status, body := call("/v1/settings", "GET", "", server.URL(), server.Token()); status != 200 || !strings.Contains(body, `"retention":"never"`) {
		t.Fatalf("default settings: %d %s", status, body)
	}
	var mascotVisible bool
	server.SetMascotControls(func(enabled bool, _ string) { mascotVisible = enabled })
	if next, err := server.ToggleMascot(ctx); err != nil || next.MascotEnabled || mascotVisible {
		t.Fatalf("hide pixel pal: enabled=%t visible=%t err=%v", next.MascotEnabled, mascotVisible, err)
	}
	if next, err := server.ToggleMascot(ctx); err != nil || !next.MascotEnabled || !mascotVisible {
		t.Fatalf("restore pixel pal: enabled=%t visible=%t err=%v", next.MascotEnabled, mascotVisible, err)
	}
	if status, body := call("/v1/settings", "POST", `{"theme":"dark","shortcut":"Ctrl+Alt+V","retention":"6m","startAtLogin":false}`, server.URL(), server.Token()); status != 200 || !strings.Contains(body, `"activeShortcut":"Ctrl+Alt+V"`) || startupEnabled {
		t.Fatalf("save settings: %d %s startup=%t", status, body, startupEnabled)
	}
	if status, body := call("/v1/settings", "GET", "", server.URL(), server.Token()); status != 200 || !strings.Contains(body, `"theme":"dark"`) {
		t.Fatalf("persisted settings: %d %s", status, body)
	}
	if status, _ := call("/v1/settings", "POST", `{"theme":"purple","shortcut":"auto","retention":"never","startAtLogin":false}`, server.URL(), server.Token()); status != http.StatusBadRequest {
		t.Fatalf("invalid settings status=%d", status)
	}
	if status, _ := call("/v1/open-dashboard", "POST", `{}`, server.URL(), server.Token()); status != http.StatusNoContent || !openedDashboard {
		t.Fatalf("open dashboard: %d, called=%t", status, openedDashboard)
	}
	server.SetOpenConversion(func(clipID string) {
		if clipID != id.String() {
			t.Errorf("wrong conversion clip %q", clipID)
		}
	})
	if status, _ := call("/v1/open-conversion/"+id.String(), "POST", `{}`, server.URL(), server.Token()); status != http.StatusNoContent {
		t.Fatalf("open conversion: %d", status)
	}
	if status, _ := call("/v1/clipboard/text", "POST", "Converted result", server.URL(), server.Token()); status != http.StatusNoContent || copiedText != "Converted result" {
		t.Fatalf("copy text: %d, value %q", status, copiedText)
	}
	imageData := image.NewRGBA(image.Rect(0, 0, 1, 1))
	imageData.Set(0, 0, color.RGBA{R: 255, A: 255})
	var pngBody bytes.Buffer
	if err := png.Encode(&pngBody, imageData); err != nil {
		t.Fatal(err)
	}
	copyRequest, err := http.NewRequest("POST", server.URL()+"/v1/clipboard/image", bytes.NewReader(pngBody.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	copyRequest.Header.Set("Origin", server.URL())
	copyRequest.Header.Set("Authorization", "Bearer "+server.Token())
	copyRequest.Header.Set("Content-Type", "image/png")
	copyResponse, err := http.DefaultClient.Do(copyRequest)
	if err != nil {
		t.Fatal(err)
	}
	copyResponse.Body.Close()
	if copyResponse.StatusCode != http.StatusNoContent || !bytes.Equal(copiedPNG, pngBody.Bytes()) {
		t.Fatalf("copy image: status %d, bytes %d", copyResponse.StatusCode, len(copiedPNG))
	}
	status, folderBody := call("/v1/folders", "POST", `{"name":"Research"}`, server.URL(), server.Token())
	if status != 200 {
		t.Fatalf("create folder: %d", status)
	}
	var createdFolder struct {
		Id string `json:"id"`
	}
	if err := json.Unmarshal([]byte(folderBody), &createdFolder); err != nil || createdFolder.Id == "" {
		t.Fatalf("decode created folder: %q: %v", folderBody, err)
	}
	if status, _ := call("/v1/folders/"+createdFolder.Id+"/rename", "POST", `{"name":"References"}`, server.URL(), server.Token()); status != http.StatusNoContent {
		t.Fatalf("rename folder: %d", status)
	}
	if status, body := call("/v1/library", "GET", "", server.URL(), server.Token()); status != 200 || !strings.Contains(body, `"name":"References"`) || strings.Contains(body, `"name":"Research"`) {
		t.Fatalf("renamed folder was not in library: %d %s", status, body)
	}
	if status, _ := call("/v1/folders/"+createdFolder.Id+"/rename", "POST", `{"name":"Oops","parentId":"`+uuid.NewString()+`"}`, server.URL(), server.Token()); status != http.StatusBadRequest {
		t.Fatalf("rename unexpectedly changed parent: %d", status)
	}
	if status, _ := call("/v1/snips/"+id.String()+"/pin", "POST", `{"value":true}`, server.URL(), server.Token()); status != http.StatusNoContent {
		t.Fatalf("pin: %d", status)
	}
	if status, _ := call("/v1/snips/"+id.String()+"/add-label", "POST", `{"label":"useful"}`, server.URL(), server.Token()); status != http.StatusNoContent {
		t.Fatalf("label: %d", status)
	}
	if status, body := call("/v1/library", "GET", "", server.URL(), server.Token()); status != 200 || !strings.Contains(body, `"pinned":true`) || !strings.Contains(body, "useful") {
		t.Fatalf("updated library: %d %s", status, body)
	}
	if status, _ := call("/v1/snips/"+id.String()+"/restore", "POST", `{}`, server.URL(), server.Token()); status != http.StatusNoContent || restorer.restored != id {
		t.Fatalf("restore: %d %s", status, restorer.restored)
	}
	if status, _ := call("/v1/snips/"+id.String()+"/trash", "POST", `{}`, server.URL(), server.Token()); status != http.StatusNoContent {
		t.Fatalf("trash: %d", status)
	}
	if status, body := call("/v1/library", "GET", "", server.URL(), server.Token()); status != 200 || strings.Contains(body, content) {
		t.Fatalf("deleted clip still in library: %d %s", status, body)
	}
}
