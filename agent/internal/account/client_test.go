package account

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform/secrets"
	"github.com/snipwise/pkg/enrollment"
)

type memorySecrets map[string]string

func (m memorySecrets) Get(key string) (string, error) {
	value, ok := m[key]
	if !ok {
		return "", secrets.ErrNotFound
	}
	return value, nil
}
func (m memorySecrets) Set(key, value string) error { m[key] = value; return nil }
func (m memorySecrets) Delete(key string) error     { delete(m, key); return nil }

func TestAccountAPIOrigin(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1:8080", true},
		{"http://localhost:8080/", true},
		{"https://snipwise-api.onrender.com", true},
		{"https://api.example.com:8443/", true},
		{"http://api.example.com", false},
		{"http://127.0.0.1", false},
		{"http://127.0.0.2:8080", false},
		{"https://user:pass@api.example.com", false},
		{"https://api.example.com/path", false},
		{"https://api.example.com?token=secret", false},
		{"https://api.example.com#fragment", false},
		{"https://", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			_, err := New(tc.url, memorySecrets{})
			if (err == nil) != tc.want {
				t.Fatalf("New(%q) error = %v, want accepted = %t", tc.url, err, tc.want)
			}
		})
	}
}

func TestRecoveryAndEnrollmentOnSecondDevice(t *testing.T) {
	phrase, err := NewRecoveryPhrase()
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(phrase)) != 24 {
		t.Fatalf("recovery words=%d", len(strings.Fields(phrase)))
	}
	root, key, err := recoveryPrivate(phrase)
	if err != nil {
		t.Fatal(err)
	}
	root2, key2, err := recoveryPrivate(phrase)
	if err != nil || !root.Public().(ed25519.PublicKey).Equal(root2.Public()) || key != key2 {
		t.Fatal("recovery is not deterministic")
	}
	if _, _, err := recoveryPrivate("not a recovery phrase"); err == nil {
		t.Fatal("invalid phrase accepted")
	}
	userID := uuid.New()
	registered := map[uuid.UUID]ed25519.PublicKey{}
	writeJSON := func(w http.ResponseWriter, value any) {
		if err := json.NewEncoder(w).Encode(value); err != nil {
			t.Error(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/register":
			var input struct {
				RecoveryPublicKey string `json:"recoveryPublicKey"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.RecoveryPublicKey != base64.RawURLEncoding.EncodeToString(root.Public().(ed25519.PublicKey)) {
				t.Error("wrong recovery key")
				http.Error(w, "bad key", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, map[string]any{"user": map[string]string{"id": userID.String(), "email": "test@example.com"}, "accessToken": "access", "refreshToken": "refresh", "expiresIn": 900})
		case "/v1/auth/login":
			writeJSON(w, map[string]any{"user": map[string]string{"id": userID.String(), "email": "test@example.com"}, "accessToken": "access", "refreshToken": "refresh", "expiresIn": 900})
		case "/v1/me":
			writeJSON(w, map[string]string{"recoveryPublicKey": base64.RawURLEncoding.EncodeToString(root.Public().(ed25519.PublicKey))})
		case "/v1/devices":
			if r.Method == http.MethodPost {
				var input struct {
					ID                  string `json:"id"`
					PublicKey           string `json:"publicKey"`
					EnrollmentSignature string `json:"enrollmentSignature"`
				}
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Error(err)
					http.Error(w, "bad", http.StatusBadRequest)
					return
				}
				id, err := uuid.Parse(input.ID)
				if err != nil {
					t.Error(err)
					http.Error(w, "bad id", http.StatusBadRequest)
					return
				}
				pub, err := base64.RawURLEncoding.DecodeString(input.PublicKey)
				if err != nil {
					t.Error(err)
					http.Error(w, "bad key", http.StatusBadRequest)
					return
				}
				signature, err := base64.RawURLEncoding.DecodeString(input.EnrollmentSignature)
				if err != nil {
					t.Error(err)
					http.Error(w, "bad signature", http.StatusBadRequest)
					return
				}
				if err := enrollment.Verify(root.Public().(ed25519.PublicKey), userID, id, pub, signature); err != nil {
					t.Error(err)
					http.Error(w, "bad proof", http.StatusForbidden)
					return
				}
				registered[id] = pub
				w.WriteHeader(http.StatusCreated)
				return
			}
			var devices []map[string]string
			for id, pub := range registered {
				devices = append(devices, map[string]string{"id": id.String(), "publicKey": base64.RawURLEncoding.EncodeToString(pub)})
			}
			writeJSON(w, map[string]any{"devices": devices})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	first, err := New(server.URL, memorySecrets{})
	if err != nil {
		t.Fatal(err)
	}
	firstStatus, err := first.Register(ctx, "test@example.com", "strong password here", phrase)
	if err != nil {
		t.Fatal(err)
	}
	second, err := New(server.URL, memorySecrets{})
	if err != nil {
		t.Fatal(err)
	}
	secondStatus, err := second.Login(ctx, "test@example.com", "strong password here", phrase)
	if err != nil {
		t.Fatal(err)
	}
	if firstStatus.DeviceID == secondStatus.DeviceID || len(registered) != 2 {
		t.Fatalf("devices=%v %v registered=%d", firstStatus.DeviceID, secondStatus.DeviceID, len(registered))
	}
	_, _, _, recovered, err := second.VaultMaterial(ctx)
	if err != nil || recovered != key {
		t.Fatalf("vault key differs err=%v", err)
	}
	if _, err := second.Devices(ctx); err != nil {
		t.Fatal(err)
	}
}
