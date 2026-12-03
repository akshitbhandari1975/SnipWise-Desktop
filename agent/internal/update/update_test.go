package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	platformupdates "github.com/snipwise/agent/internal/platform/updates"
)

func TestCheckStagesOnlySignedInstaller(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	installer := []byte("installer test fixture")
	hash := sha256.Sum256(installer)
	manifestBytes, err := json.Marshal(Manifest{
		Version: "0.2.1", Channel: "beta", InstallerName: "SnipWise-Setup-0.2.1-x64.exe",
		SHA256: hex.EncodeToString(hash[:]), Size: int64(len(installer)),
	})
	if err != nil {
		t.Fatal(err)
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, manifestBytes))
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(data []byte) {
			if _, err := w.Write(data); err != nil {
				t.Errorf("write test response: %v", err)
			}
		}
		switch r.URL.Path {
		case "/releases":
			if err := json.NewEncoder(w).Encode([]release{{TagName: "beta-0.2.1", Prerelease: true, Assets: []asset{
				{Name: "snipwise-update.json", URL: server.URL + "/manifest", Size: int64(len(manifestBytes))},
				{Name: "snipwise-update.json.sig", URL: server.URL + "/signature", Size: int64(len(signature))},
				{Name: "SnipWise-Setup-0.2.1-x64.exe", URL: server.URL + "/installer", Size: int64(len(installer))},
			}}}); err != nil {
				t.Errorf("write release feed: %v", err)
			}
		case "/manifest":
			write(manifestBytes)
		case "/signature":
			write([]byte(signature))
		case "/installer":
			write(installer)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), FeedURL: server.URL + "/releases", PublicKey: publicKey, Current: "0.2.0", Store: platformupdates.FileStore{Dir: t.TempDir()}}
	ready, err := client.Check(context.Background())
	if err != nil || ready == nil || ready.Version != "0.2.1" || !ready.Verify() {
		t.Fatalf("valid signed update not staged: ready=%+v err=%v", ready, err)
	}
	if err := os.WriteFile(ready.Path, []byte("tampered after download"), 0600); err != nil {
		t.Fatal(err)
	}
	if ready.Verify() {
		t.Fatal("tampered installer passed final verification")
	}
	repaired, err := client.Check(context.Background())
	if err != nil || repaired == nil || !repaired.Verify() {
		t.Fatalf("tampered staged installer was not replaced: ready=%+v err=%v", repaired, err)
	}
	manifestBytes = append(manifestBytes, ' ')
	if _, err := client.Check(context.Background()); err == nil {
		t.Fatal("modified manifest passed signature verification")
	}
}

func TestCheckIgnoresOlderAndDraftReleases(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := json.NewEncoder(w).Encode([]release{
			{TagName: "beta-0.3.0", Draft: true, Prerelease: true},
			{TagName: "beta-0.2.0", Prerelease: true},
			{TagName: "v0.4.0", Prerelease: false},
		}); err != nil {
			t.Errorf("write release feed: %v", err)
		}
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), FeedURL: server.URL, PublicKey: publicKey, Current: "0.2.0", Store: platformupdates.FileStore{Dir: t.TempDir()}}
	ready, err := client.Check(context.Background())
	if err != nil || ready != nil {
		t.Fatalf("unexpected update: ready=%+v err=%v", ready, err)
	}
}
