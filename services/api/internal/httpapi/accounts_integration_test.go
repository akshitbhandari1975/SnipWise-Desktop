package httpapi_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/snipwise/api/internal/db"
	"github.com/snipwise/api/internal/httpapi"
	"github.com/snipwise/api/internal/identity"
	"github.com/snipwise/pkg/enrollment"
)

type fakeGoogleVerifier struct {
	email   string
	subject string
}

func (f fakeGoogleVerifier) Verify(_ context.Context, token string) (identity.GoogleIdentity, error) {
	if token != "valid-test-token" {
		return identity.GoogleIdentity{}, errors.New("invalid")
	}
	return identity.GoogleIdentity{Email: f.email, Subject: f.subject}, nil
}

func TestGoogleLoginAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("SNIPWISE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SNIPWISE_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	identifier := uuid.NewString()
	accounts := httpapi.NewAccounts(pool, 2)
	accounts.SetGoogleVerifier(fakeGoogleVerifier{email: "google-" + identifier + "@example.invalid", subject: "google-" + identifier})
	server := httptest.NewServer(httpapi.New(httpapi.Deps{Accounts: accounts}))
	defer server.Close()
	post := func(token, pub, sig string) (int, map[string]any) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"idToken": token, "recoveryPublicKey": pub, "recoverySignature": sig})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/auth/google", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var payload map[string]any
		if response.StatusCode == http.StatusOK {
			if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
		}
		return response.StatusCode, payload
	}
	if status, _ := post("bad", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("invalid token: %d", status)
	}
	if status, _ := post("valid-test-token", "", ""); status != http.StatusPreconditionRequired {
		t.Fatalf("missing recovery proof: %d", status)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	message, err := enrollment.GoogleLinkSigningBytes("google-" + identifier)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := base64.RawURLEncoding.EncodeToString(pub)
	signature := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, message))
	if status, _ := post("valid-test-token", publicKey, base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte("wrong subject")))); status != http.StatusForbidden {
		t.Fatalf("wrong proof: %d", status)
	}
	status, created := post("valid-test-token", publicKey, signature)
	if status != http.StatusOK {
		t.Fatalf("Google signup: %d", status)
	}
	userID, err := uuid.Parse(created["user"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := db.New(pool).DeleteUser(cleanupCtx, pgtype.UUID{Bytes: [16]byte(userID), Valid: true}); err != nil {
			t.Errorf("cleanup Google test account: %v", err)
		}
	}()
	status, replay := post("valid-test-token", "", "")
	if status != http.StatusOK || replay["user"].(map[string]any)["id"] != userID.String() {
		t.Fatalf("Google sign-in did not restore the same vault: %d", status)
	}
}

func TestSignedInVaultLinksOnlyMatchingGoogleAccount(t *testing.T) {
	dsn := os.Getenv("SNIPWISE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SNIPWISE_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	identifier := uuid.NewString()
	email, subject := "link-"+identifier+"@example.invalid", "subject-"+identifier
	accounts := httpapi.NewAccounts(pool, 2)
	accounts.SetGoogleVerifier(fakeGoogleVerifier{email: email, subject: subject})
	server := httptest.NewServer(httpapi.New(httpapi.Deps{Accounts: accounts}))
	defer server.Close()
	post := func(path string, payload any, access string) (int, map[string]any) {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if access != "" {
			req.Header.Set("Authorization", "Bearer "+access)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var body map[string]any
		if response.StatusCode == http.StatusCreated {
			if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
		}
		return response.StatusCode, body
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := base64.RawURLEncoding.EncodeToString(pub)
	status, registered := post("/v1/auth/register", map[string]string{"email": email, "password": "long test password for link", "recoveryPublicKey": publicKey}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: %d", status)
	}
	userID, err := uuid.Parse(registered["user"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := db.New(pool).DeleteUser(cleanupCtx, pgtype.UUID{Bytes: [16]byte(userID), Valid: true}); err != nil {
			t.Errorf("cleanup linked account: %v", err)
		}
	}()
	access := registered["accessToken"].(string)
	message, err := enrollment.GoogleLinkSigningBytes(subject)
	if err != nil {
		t.Fatal(err)
	}
	request := map[string]string{"idToken": "valid-test-token", "recoveryPublicKey": publicKey, "recoverySignature": base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, message))}
	if status, _ := post("/v1/auth/google/link", request, ""); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated link: %d", status)
	}
	request["recoverySignature"] = base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte("wrong")))
	if status, _ := post("/v1/auth/google/link", request, access); status != http.StatusForbidden {
		t.Fatalf("wrong recovery proof: %d", status)
	}
	request["recoverySignature"] = base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, message))
	if status, _ := post("/v1/auth/google/link", request, access); status != http.StatusNoContent {
		t.Fatalf("link: %d", status)
	}
	if status, _ := post("/v1/auth/google/link", request, access); status != http.StatusNoContent {
		t.Fatalf("idempotent link: %d", status)
	}
}

// Run with SNIPWISE_TEST_DATABASE_URL set to an isolated development database.
// The test deletes only its own randomly named account and cascaded rows.
func TestAccountAndDeviceFlowAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("SNIPWISE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SNIPWISE_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	server := httptest.NewServer(httpapi.New(httpapi.Deps{Accounts: httpapi.NewAccounts(pool, 2)}))
	defer server.Close()
	client := server.Client()
	post := func(path string, body any, token string) (int, map[string]any) {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var payload map[string]any
		if err := json.NewDecoder(res.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) && res.StatusCode >= 200 && res.StatusCode < 300 {
			t.Fatal(err)
		}
		return res.StatusCode, payload
	}

	recoveryPub, recoveryPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	email := "test-" + uuid.NewString() + "@example.invalid"
	password := "a test password with enough length"
	status, account := post("/v1/auth/register", map[string]string{"email": email, "password": password, "recoveryPublicKey": base64.RawURLEncoding.EncodeToString(recoveryPub)}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: status %d", status)
	}
	userID, err := uuid.Parse(account["user"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := db.New(pool).DeleteUser(cleanupCtx, pgtype.UUID{Bytes: [16]byte(userID), Valid: true}); err != nil {
			t.Errorf("cleanup test account: %v", err)
		}
	}()
	if status, _ := post("/v1/auth/login", map[string]string{"email": email, "password": "wrong password"}, ""); status != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", status)
	}
	status, login := post("/v1/auth/login", map[string]string{"email": email, "password": password}, "")
	if status != http.StatusOK {
		t.Fatalf("login: %d", status)
	}
	access := login["accessToken"].(string)
	devicePub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := uuid.New()
	message, err := enrollment.SigningBytes(userID, deviceID, devicePub)
	if err != nil {
		t.Fatal(err)
	}
	proof := ed25519.Sign(recoveryPriv, message)
	device := map[string]string{"id": deviceID.String(), "name": "Test Windows", "os": "windows", "publicKey": base64.RawURLEncoding.EncodeToString(devicePub), "enrollmentSignature": base64.RawURLEncoding.EncodeToString(proof)}
	if status, _ := post("/v1/devices", device, access); status != http.StatusCreated {
		t.Fatalf("register device: %d", status)
	}
	if status, _ := post("/v1/devices", device, access); status != http.StatusConflict {
		t.Fatalf("duplicate device: %d", status)
	}
	status, rotated := post("/v1/auth/refresh", map[string]string{"refreshToken": login["refreshToken"].(string)}, "")
	if status != http.StatusOK || rotated["accessToken"] == "" {
		t.Fatalf("refresh: %d", status)
	}
	if status, _ := post("/v1/auth/refresh", map[string]string{"refreshToken": login["refreshToken"].(string)}, ""); status != http.StatusUnauthorized {
		t.Fatalf("replayed refresh: %d", status)
	}
}
