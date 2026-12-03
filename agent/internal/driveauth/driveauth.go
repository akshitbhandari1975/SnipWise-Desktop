// Package driveauth owns desktop Google OAuth. One browser consent requests
// identity and appDataFolder access. Refresh tokens stay in the OS store.
package driveauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/snipwise/agent/internal/platform/browser"
	"github.com/snipwise/agent/internal/platform/secrets"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
)

type Connector struct {
	ClientID     string
	ClientSecret string
	Secrets      secrets.Store
	Browser      browser.Opener
}

func (c Connector) key(userID string) string { return "google-drive/" + userID }
func (c Connector) Configured() bool         { return strings.TrimSpace(c.ClientID) != "" }
func (c Connector) Connected(userID string) (bool, error) {
	if !c.Configured() {
		return false, nil
	}
	_, err := c.Secrets.Get(c.key(userID))
	if errors.Is(err, secrets.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
func (c Connector) config(redirect string) oauth2.Config {
	return oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: redirect, Endpoint: google.Endpoint, Scopes: []string{"openid", "email", drive.DriveAppdataScope}}
}

type Authorization struct {
	IDToken string
	Token   *oauth2.Token
}

// Authorize uses a short-lived loopback callback with OAuth state and PKCE.
// Only the user's system browser sees Google's login and consent screens.
func (c Connector) Authorize(ctx context.Context) (Authorization, error) {
	if !c.Configured() {
		return Authorization{}, errors.New("google OAuth Desktop client ID is not configured")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return Authorization{}, fmt.Errorf("drive: OAuth callback unavailable: %w", err)
	}
	defer listener.Close()
	redirect := "http://" + listener.Addr().String() + "/callback"
	config := c.config(redirect)
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return Authorization{}, err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return Authorization{}, err
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	verifier := oauth2.GenerateVerifier()
	type result struct {
		code string
		err  error
	}
	done := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "Invalid OAuth state", http.StatusBadRequest)
			return
		}
		if reason := r.URL.Query().Get("error"); reason != "" {
			select {
			case done <- result{err: fmt.Errorf("google authorization: %s", reason)}:
			default:
			}
			http.Error(w, "Google Drive was not connected. You can close this tab.", http.StatusBadRequest)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = fmt.Fprint(w, "<!doctype html><title>SnipWise</title><p>Google sign-in complete. Return to SnipWise and close this tab.</p>")
		select {
		case done <- result{code: code}:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case done <- result{err: fmt.Errorf("drive: OAuth callback server: %w", err)}:
			default:
			}
		}
	}()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			if closeErr := server.Close(); closeErr != nil {
				slog.Warn("drive OAuth callback close failed", slog.Any("err", closeErr))
			}
		}
	}()
	url := config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("nonce", nonce))
	if c.Browser == nil {
		return Authorization{}, errors.New("drive: system browser unavailable")
	}
	if err := c.Browser.Open(url); err != nil {
		return Authorization{}, err
	}
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return Authorization{}, ctx.Err()
	case <-timer.C:
		return Authorization{}, errors.New("drive: Google authorization timed out")
	case answer := <-done:
		if answer.err != nil {
			return Authorization{}, answer.err
		}
		token, err := config.Exchange(ctx, answer.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return Authorization{}, fmt.Errorf("drive: token exchange failed: %w", err)
		}
		if token.RefreshToken == "" {
			return Authorization{}, errors.New("drive: Google did not return an offline refresh token")
		}
		rawID, ok := token.Extra("id_token").(string)
		if !ok || rawID == "" {
			return Authorization{}, errors.New("drive: Google did not return a sign-in token")
		}
		payload, err := idtoken.ParsePayload(rawID)
		if err != nil {
			return Authorization{}, errors.New("drive: invalid Google sign-in response")
		}
		if payload.Claims["nonce"] != nonce {
			return Authorization{}, errors.New("drive: Google sign-in nonce mismatch")
		}
		return Authorization{IDToken: rawID, Token: token}, nil
	}
}

func (c Connector) SaveToken(userID string, token *oauth2.Token) error {
	if userID == "" || token == nil || token.RefreshToken == "" {
		return errors.New("drive: invalid credential")
	}
	encoded, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return c.Secrets.Set(c.key(userID), string(encoded))
}

type persistedSource struct {
	source   oauth2.TokenSource
	secure   secrets.Store
	key      string
	previous string
}

func (p *persistedSource) Token() (*oauth2.Token, error) {
	token, err := p.source.Token()
	if err != nil {
		return nil, err
	}
	if token.RefreshToken != "" {
		encoded, err := json.Marshal(token)
		if err != nil {
			return nil, err
		}
		if string(encoded) != p.previous {
			if err := p.secure.Set(p.key, string(encoded)); err != nil {
				return nil, err
			}
			p.previous = string(encoded)
		}
	}
	return token, nil
}

func (c Connector) Files(ctx context.Context, userID string) (*drive.FilesService, error) {
	if !c.Configured() {
		return nil, errors.New("drive: OAuth client not configured")
	}
	raw, err := c.Secrets.Get(c.key(userID))
	if err != nil {
		return nil, err
	}
	var token oauth2.Token
	if err := json.Unmarshal([]byte(raw), &token); err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, errors.New("drive: no refresh token")
	}
	config := c.config("")
	source := &persistedSource{source: config.TokenSource(ctx, &token), secure: c.Secrets, key: c.key(userID), previous: raw}
	service, err := drive.NewService(ctx, option.WithHTTPClient(oauth2.NewClient(ctx, source)))
	if err != nil {
		return nil, err
	}
	return service.Files, nil
}

func (c Connector) Disconnect(userID string) error { return c.Secrets.Delete(c.key(userID)) }

// Escape is used only for human-readable OAuth error copy, never for tokens.
func Escape(message string) string { return html.EscapeString(message) }
