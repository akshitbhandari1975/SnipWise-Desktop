package account

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform/secrets"
	"github.com/snipwise/pkg/enrollment"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/hkdf"
	"google.golang.org/api/idtoken"
)

type Client struct {
	base      string
	http      *http.Client
	secrets   secrets.Store
	refreshMu sync.Mutex
	validated atomic.Bool
}

type Session struct {
	User struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int    `json:"expiresIn"`
}
type Status struct {
	SignedIn    bool   `json:"signedIn"`
	Email       string `json:"email,omitempty"`
	UserID      string `json:"userId,omitempty"`
	DeviceID    string `json:"deviceId,omitempty"`
	DeviceReady bool   `json:"deviceReady"`
}
type savedSession struct {
	Session   Session   `json:"session"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// New accepts a loopback test API or a TLS-protected hosted control plane.
// Credentials never enter the embedded browser's storage or a clip data path.
func New(base string, secure secrets.Store) (*Client, error) {
	u, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(base), "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return nil, errors.New("account: API URL must be a loopback HTTP or hosted HTTPS origin")
	}
	loopback := u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") && u.Port() != ""
	if !loopback && u.Scheme != "https" {
		return nil, errors.New("account: API URL must be a loopback HTTP or hosted HTTPS origin")
	}
	return &Client{base: u.String(), http: &http.Client{
		Timeout: 20 * time.Second,
		// Never forward account credentials through an HTTP or cross-origin redirect.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, secrets: secure}, nil
}

func NewRecoveryPhrase() (string, error) {
	entropy, err := bip39.NewEntropy(256)
	if err != nil {
		return "", err
	}
	return bip39.NewMnemonic(entropy)
}

func recoveryPrivate(phrase string) (ed25519.PrivateKey, [32]byte, error) {
	var vault [32]byte
	phrase = strings.Join(strings.Fields(strings.ToLower(phrase)), " ")
	if !bip39.IsMnemonicValid(phrase) {
		return nil, vault, errors.New("account: invalid 24-word recovery phrase")
	}
	entropy, err := bip39.EntropyFromMnemonic(phrase)
	if err != nil || len(entropy) != 32 {
		return nil, vault, errors.New("account: invalid recovery entropy")
	}
	var rootSeed [32]byte
	if _, err := io.ReadFull(hkdf.New(sha256.New, entropy, nil, []byte("snipwise-recovery-signing-v1")), rootSeed[:]); err != nil {
		return nil, vault, err
	}
	if _, err := io.ReadFull(hkdf.New(sha256.New, entropy, nil, []byte("snipwise-vault-encryption-v1")), vault[:]); err != nil {
		return nil, vault, err
	}
	return ed25519.NewKeyFromSeed(rootSeed[:]), vault, nil
}

// Google sign-in stops at one of these when it needs the user's recovery
// words. The caller can ask for them and retry with the same authorization.
var (
	// ErrNewVault: this Google identity has no vault yet; create recovery words.
	ErrNewVault = errors.New("account: create recovery words to finish setting up your vault")
	// ErrPhraseNeeded: the vault exists but this device has not unlocked it.
	ErrPhraseNeeded = errors.New("account: enter your 24-word recovery phrase on this device")
)

// APIError is a non-2xx answer from the control plane.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return "account: " + e.Message }

func (c *Client) request(ctx context.Context, method, path string, body any, access string, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("account: API unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, readErr := io.ReadAll(io.LimitReader(resp.Body, 256))
		if readErr != nil {
			return fmt.Errorf("account: API returned HTTP %d: %w", resp.StatusCode, readErr)
		}
		apiErr := &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(message))}
		// A 503 usually means the control plane cannot use its database; its
		// readiness check says why (for example, migrations not applied).
		if resp.StatusCode == http.StatusServiceUnavailable && path != "/readyz" {
			if reason := c.notReadyReason(ctx); reason != "" {
				apiErr.Message = "the account service is not ready: " + reason
			}
		}
		return apiErr
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(out)
	}
	return nil
}

// notReadyReason asks the control plane why it is unavailable, if it can say.
func (c *Client) notReadyReason(ctx context.Context) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/readyz", nil)
	if err != nil {
		return ""
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var body struct {
		Reason string `json:"reason"`
	}
	if resp.StatusCode == http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) != nil {
		return ""
	}
	return body.Reason
}

func (c *Client) saveSession(session Session) error {
	encoded, err := json.Marshal(savedSession{Session: session, ExpiresAt: time.Now().Add(time.Duration(session.ExpiresIn-30) * time.Second)})
	if err != nil {
		return err
	}
	if err := c.secrets.Set("session", string(encoded)); err != nil {
		return err
	}
	c.validated.Store(true)
	return nil
}
func (c *Client) loadSession() (savedSession, error) {
	var state savedSession
	raw, err := c.secrets.Get("session")
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return state, err
	}
	return state, nil
}
func (c *Client) access(ctx context.Context) (savedSession, error) {
	state, err := c.loadSession()
	if err != nil {
		return state, err
	}
	if time.Now().Before(state.ExpiresAt) && c.validated.Load() {
		return state, nil
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	// A second caller may have refreshed while waiting for the lock.
	state, err = c.loadSession()
	if err != nil || (time.Now().Before(state.ExpiresAt) && c.validated.Load()) {
		return state, err
	}
	var refreshed struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresIn    int    `json:"expiresIn"`
	}
	if err := c.request(ctx, http.MethodPost, "/v1/auth/refresh", map[string]string{"refreshToken": state.Session.RefreshToken}, "", &refreshed); err != nil {
		return state, err
	}
	state.Session.AccessToken, state.Session.RefreshToken, state.Session.ExpiresIn = refreshed.AccessToken, refreshed.RefreshToken, refreshed.ExpiresIn
	if err := c.saveSession(state.Session); err != nil {
		return state, err
	}
	return c.loadSession()
}

func (c *Client) Register(ctx context.Context, email, password, phrase string) (Status, error) {
	root, _, err := recoveryPrivate(phrase)
	if err != nil {
		return Status{}, err
	}
	var session Session
	err = c.request(ctx, http.MethodPost, "/v1/auth/register", map[string]string{
		"email": email, "password": password,
		"recoveryPublicKey": base64.RawURLEncoding.EncodeToString(root.Public().(ed25519.PublicKey)),
	}, "", &session)
	if err != nil {
		return Status{}, err
	}
	if err := c.secrets.Set("recovery/"+session.User.ID, strings.Join(strings.Fields(strings.ToLower(phrase)), " ")); err != nil {
		return Status{}, err
	}
	if err := c.saveSession(session); err != nil {
		return Status{}, err
	}
	return c.enroll(ctx, root)
}

func (c *Client) Login(ctx context.Context, email, password, phrase string) (Status, error) {
	var session Session
	if err := c.request(ctx, http.MethodPost, "/v1/auth/login", map[string]string{"email": email, "password": password}, "", &session); err != nil {
		return Status{}, err
	}
	return c.finishLogin(ctx, session, phrase)
}

func (c *Client) LoginGoogle(ctx context.Context, rawIDToken, phrase string) (Status, error) {
	request := map[string]string{"idToken": rawIDToken}
	if phrase != "" {
		pub, sig, err := googleRecoveryProof(rawIDToken, phrase)
		if err != nil {
			return Status{}, err
		}
		request["recoveryPublicKey"] = pub
		request["recoverySignature"] = sig
	}
	var session Session
	if err := c.request(ctx, http.MethodPost, "/v1/auth/google", request, "", &session); err != nil {
		var apiErr *APIError
		if phrase == "" && errors.As(err, &apiErr) && apiErr.Status == http.StatusPreconditionRequired {
			return Status{}, ErrNewVault
		}
		return Status{}, err
	}
	return c.finishLogin(ctx, session, phrase)
}

func googleRecoveryProof(rawIDToken, phrase string) (string, string, error) {
	root, _, err := recoveryPrivate(phrase)
	if err != nil {
		return "", "", err
	}
	payload, err := idtoken.ParsePayload(rawIDToken)
	if err != nil {
		return "", "", errors.New("account: invalid Google sign-in token")
	}
	message, err := enrollment.GoogleLinkSigningBytes(payload.Subject)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(root.Public().(ed25519.PublicKey)), base64.RawURLEncoding.EncodeToString(ed25519.Sign(root, message)), nil
}

// LinkGoogle binds this signed-in vault to the authorized Google account.
// The device's stored recovery key proves the user owns the encrypted vault.
func (c *Client) LinkGoogle(ctx context.Context, rawIDToken string) (string, error) {
	state, err := c.access(ctx)
	if err != nil {
		return "", err
	}
	phrase, err := c.secrets.Get("recovery/" + state.Session.User.ID)
	if err != nil {
		return "", errors.New("account: recovery phrase is unavailable on this device")
	}
	pub, sig, err := googleRecoveryProof(rawIDToken, phrase)
	if err != nil {
		return "", err
	}
	if err := c.request(ctx, http.MethodPost, "/v1/auth/google/link", map[string]string{
		"idToken": rawIDToken, "recoveryPublicKey": pub, "recoverySignature": sig,
	}, state.Session.AccessToken, nil); err != nil {
		return "", err
	}
	return state.Session.User.ID, nil
}

func (c *Client) finishLogin(ctx context.Context, session Session, phrase string) (Status, error) {
	if phrase == "" {
		var err error
		phrase, err = c.secrets.Get("recovery/" + session.User.ID)
		if err != nil {
			return Status{}, ErrPhraseNeeded
		}
	}
	root, _, err := recoveryPrivate(phrase)
	if err != nil {
		return Status{}, err
	}
	var me struct {
		RecoveryPublicKey string `json:"recoveryPublicKey"`
	}
	if err := c.request(ctx, http.MethodGet, "/v1/me", nil, session.AccessToken, &me); err != nil {
		return Status{}, err
	}
	if base64.RawURLEncoding.EncodeToString(root.Public().(ed25519.PublicKey)) != me.RecoveryPublicKey {
		return Status{}, errors.New("account: recovery phrase does not match this account")
	}
	if err := c.secrets.Set("recovery/"+session.User.ID, strings.Join(strings.Fields(strings.ToLower(phrase)), " ")); err != nil {
		return Status{}, err
	}
	if err := c.saveSession(session); err != nil {
		return Status{}, err
	}
	return c.enroll(ctx, root)
}

func (c *Client) enroll(ctx context.Context, root ed25519.PrivateKey) (Status, error) {
	state, err := c.access(ctx)
	if err != nil {
		return Status{}, err
	}
	userID, err := uuid.Parse(state.Session.User.ID)
	if err != nil {
		return Status{}, err
	}
	var device struct {
		ID      string `json:"id"`
		Private string `json:"private"`
	}
	if raw, err := c.secrets.Get("device/" + state.Session.User.ID); err == nil {
		if err := json.Unmarshal([]byte(raw), &device); err != nil {
			return Status{}, fmt.Errorf("account: stored device is invalid: %w", err)
		}
	} else if !errors.Is(err, secrets.ErrNotFound) {
		return Status{}, err
	}
	if device.ID == "" || device.Private == "" {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return Status{}, err
		}
		deviceID := uuid.New()
		message, err := enrollment.SigningBytes(userID, deviceID, pub)
		if err != nil {
			return Status{}, err
		}
		signature := ed25519.Sign(root, message)
		err = c.request(ctx, http.MethodPost, "/v1/devices", map[string]string{
			"id": deviceID.String(), "name": "Windows desktop", "os": "windows",
			"publicKey":           base64.RawURLEncoding.EncodeToString(pub),
			"enrollmentSignature": base64.RawURLEncoding.EncodeToString(signature),
		}, state.Session.AccessToken, nil)
		if err != nil {
			return Status{}, err
		}
		device.ID = deviceID.String()
		device.Private = base64.RawURLEncoding.EncodeToString(priv)
		encoded, err := json.Marshal(device)
		if err != nil {
			return Status{}, err
		}
		if err := c.secrets.Set("device/"+state.Session.User.ID, string(encoded)); err != nil {
			return Status{}, err
		}
	}
	return Status{SignedIn: true, Email: state.Session.User.Email, UserID: state.Session.User.ID, DeviceID: device.ID, DeviceReady: true}, nil
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	state, err := c.access(ctx)
	if errors.Is(err, secrets.ErrNotFound) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	_, err = c.secrets.Get("device/" + state.Session.User.ID)
	return Status{SignedIn: true, Email: state.Session.User.Email, UserID: state.Session.User.ID, DeviceReady: err == nil}, nil
}

func (c *Client) Logout(ctx context.Context) error {
	state, err := c.loadSession()
	if err != nil {
		return err
	}
	remoteErr := c.request(ctx, http.MethodPost, "/v1/auth/logout", struct{}{}, state.Session.AccessToken, nil)
	localErr := c.secrets.Delete("session")
	c.validated.Store(false)
	return errors.Join(remoteErr, localErr)
}

// VaultMaterial returns credentials only to the native sync worker.
func (c *Client) VaultMaterial(ctx context.Context) (uuid.UUID, uuid.UUID, ed25519.PrivateKey, [32]byte, error) {
	var empty [32]byte
	state, err := c.access(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	phrase, err := c.secrets.Get("recovery/" + state.Session.User.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	_, key, err := recoveryPrivate(phrase)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	raw, err := c.secrets.Get("device/" + state.Session.User.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	var device struct {
		ID      string `json:"id"`
		Private string `json:"private"`
	}
	if err := json.Unmarshal([]byte(raw), &device); err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	userID, err := uuid.Parse(state.Session.User.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	deviceID, err := uuid.Parse(device.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, empty, err
	}
	private, err := base64.RawURLEncoding.DecodeString(device.Private)
	if err != nil || len(private) != ed25519.PrivateKeySize {
		return uuid.Nil, uuid.Nil, nil, empty, errors.New("account: invalid stored device key")
	}
	return userID, deviceID, ed25519.PrivateKey(private), key, nil
}

func (c *Client) Devices(ctx context.Context) (map[uuid.UUID]ed25519.PublicKey, error) {
	state, err := c.access(ctx)
	if err != nil {
		return nil, err
	}
	var response struct {
		Devices []struct {
			ID        string `json:"id"`
			PublicKey string `json:"publicKey"`
		} `json:"devices"`
	}
	if err := c.request(ctx, http.MethodGet, "/v1/devices", nil, state.Session.AccessToken, &response); err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID]ed25519.PublicKey, len(response.Devices))
	for _, device := range response.Devices {
		id, err := uuid.Parse(device.ID)
		if err != nil {
			return nil, err
		}
		pub, err := base64.RawURLEncoding.DecodeString(device.PublicKey)
		if err != nil || len(pub) != ed25519.PublicKeySize {
			return nil, errors.New("account: invalid device roster")
		}
		result[id] = ed25519.PublicKey(pub)
	}
	return result, nil
}
