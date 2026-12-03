package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

type fakeDriveFile struct {
	ID, Name string
	Data     []byte
}

func TestDriveStoreUsesAppDataFolder(t *testing.T) {
	var mu sync.Mutex
	files := make(map[string]fakeDriveFile)
	created := 0
	writeJSON := func(w http.ResponseWriter, value any) {
		if err := json.NewEncoder(w).Encode(value); err != nil {
			t.Error(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/files":
			if r.URL.Query().Get("spaces") != "appDataFolder" {
				t.Errorf("wrong Drive space: %s", r.URL.RawQuery)
			}
			q := r.URL.Query().Get("q")
			for _, f := range files {
				if strings.Contains(q, "name = '"+f.Name+"'") {
					writeJSON(w, map[string]any{"files": []map[string]string{{"id": f.ID, "name": f.Name}}})
					return
				}
			}
			if _, err := w.Write([]byte(`{"files":[]}`)); err != nil {
				t.Error(err)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files":
			var metadata struct {
				Name    string   `json:"name"`
				Parents []string `json:"parents"`
			}
			media := parseUpload(t, r, &metadata)
			if len(metadata.Parents) != 1 || metadata.Parents[0] != "appDataFolder" {
				t.Errorf("wrong parent: %v", metadata.Parents)
			}
			created++
			id := fmt.Sprintf("id%d", created)
			files[id] = fakeDriveFile{ID: id, Name: metadata.Name, Data: media}
			writeJSON(w, map[string]string{"id": id})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/upload/drive/v3/files/"):
			id := strings.TrimPrefix(r.URL.Path, "/upload/drive/v3/files/")
			f := files[id]
			f.Data = parseUpload(t, r, nil)
			files[id] = f
			writeJSON(w, map[string]string{"id": id})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/files/"):
			id := strings.TrimPrefix(r.URL.Path, "/files/")
			if _, err := w.Write(files[id].Data); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected Drive request: %s %s", r.Method, r.URL.String())
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	}))
	defer server.Close()
	service, err := drive.NewService(context.Background(), option.WithEndpoint(server.URL+"/"), option.WithHTTPClient(server.Client()), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	store := NewDriveStore(service.Files, nil)
	ctx := context.Background()
	headKey := "vaults/v/heads/device.json"
	if err := store.Put(ctx, headKey, []byte("head 1")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, headKey, []byte("head 2")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, headKey)
	if err != nil || !bytes.Equal(got, []byte("head 2")) {
		t.Fatalf("head round trip: %q %v", got, err)
	}
	segmentKey := "vaults/v/segments/device/0001.bin"
	if err := store.Put(ctx, segmentKey, []byte("opaque encrypted bytes")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, segmentKey, []byte("different")); err == nil {
		t.Fatal("overwrote immutable segment")
	}
	if created != 2 {
		t.Fatalf("created %d Drive files, want 2", created)
	}
	newProcess := NewDriveStore(service.Files, store.KnownIDs())
	if _, err := newProcess.Get(ctx, headKey); err != nil {
		t.Fatal(err)
	}
}

func parseUpload(t *testing.T, r *http.Request, metadata any) []byte {
	t.Helper()
	contentType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(contentType, "multipart/") {
		reader := multipart.NewReader(r.Body, params["boundary"])
		first, err := reader.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		if metadata != nil {
			if err := json.NewDecoder(first).Decode(metadata); err != nil {
				t.Fatal(err)
			}
		}
		second, err := reader.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(second)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
