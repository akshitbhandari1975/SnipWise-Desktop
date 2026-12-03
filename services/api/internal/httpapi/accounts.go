package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/snipwise/api/internal/db"
	"github.com/snipwise/api/internal/identity"
	"github.com/snipwise/pkg/enrollment"
)

const accessLifetime = 15 * time.Minute
const refreshLifetime = 30 * 24 * time.Hour

func rollbackAccountTx(ctx context.Context, tx pgx.Tx) {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		slog.Warn("account transaction rollback failed", slog.Any("err", err))
	}
}

type accessGrant struct {
	userID    uuid.UUID
	sessionID uuid.UUID
	expires   time.Time
}

// Accounts owns SnipWise's account surface. Access tokens are opaque and
// short-lived; refresh tokens are hashed in Postgres and rotated on use.
// Clipboard content, vault keys, and Drive tokens never enter this service.
type Accounts struct {
	pool       *pgxpool.Pool
	maxDevices int32
	google     identity.GoogleVerifier
	mu         sync.Mutex
	access     map[string]accessGrant
	limiter    *authLimiter
}

func (a *Accounts) SetGoogleVerifier(verifier identity.GoogleVerifier) { a.google = verifier }

func NewAccounts(pool *pgxpool.Pool, maxDevices int32) *Accounts {
	if maxDevices < 1 {
		maxDevices = 1
	}
	// 10 attempts at once per client, then 20 per minute.
	return &Accounts{pool: pool, maxDevices: maxDevices, access: make(map[string]accessGrant), limiter: newAuthLimiter(10, 20)}
}

// SetClientIPHeader names a proxy header the deployment edge always sets
// (for example Fly-Client-IP) so rate limits apply per real client.
func (a *Accounts) SetClientIPHeader(name string) { a.limiter.header = name }

func (a *Accounts) mount(r chi.Router) {
	r.Route("/v1", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(a.limiter.middleware)
			r.Post("/auth/register", a.register)
			r.Post("/auth/login", a.login)
			r.Post("/auth/google", a.googleLogin)
			r.Post("/auth/refresh", a.refresh)
		})
		r.Group(func(r chi.Router) {
			r.Use(a.authenticate)
			r.Get("/me", a.me)
			r.Post("/auth/google/link", a.googleLink)
			r.Post("/auth/logout", a.logout)
			r.Get("/devices", a.listDevices)
			r.Post("/devices", a.registerDevice)
			r.Delete("/devices/{id}", a.revokeDevice)
		})
	})
}

type credentialsRequest struct {
	Email             string `json:"email"`
	Password          string `json:"password"`
	RecoveryPublicKey string `json:"recoveryPublicKey,omitempty"`
}

func decodeJSON[T any](w http.ResponseWriter, r *http.Request, out *T) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func normalizeEmail(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if len(v) < 3 || len(v) > 254 || strings.ContainsAny(v, " \t\n\r") || strings.Count(v, "@") != 1 {
		return ""
	}
	parts := strings.SplitN(v, "@", 2)
	if parts[0] == "" || !strings.Contains(parts[1], ".") {
		return ""
	}
	return v
}

func (a *Accounts) register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	email := normalizeEmail(req.Email)
	pub, err := base64.RawURLEncoding.DecodeString(req.RecoveryPublicKey)
	if email == "" || len(pub) != ed25519.PublicKeySize || err != nil {
		http.Error(w, "invalid email or recovery key", http.StatusBadRequest)
		return
	}
	hash, err := identity.HashPassword(req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	tx, err := a.pool.BeginTx(r.Context(), pgx.TxOptions{})
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	defer rollbackAccountTx(r.Context(), tx)
	q := db.New(tx)
	user, err := q.CreateUser(r.Context(), db.CreateUserParams{Email: email, PasswordHash: hash, RecoveryPublicKey: pub})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			http.Error(w, "email already registered", http.StatusConflict)
			return
		}
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := q.CreateEntitlement(r.Context(), db.CreateEntitlementParams{UserID: user.ID, MaxDevices: a.maxDevices}); err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	a.issueSession(w, r, pgUUID(user.ID), email, http.StatusCreated)
}

func (a *Accounts) login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	email := normalizeEmail(req.Email)
	if email == "" || len(req.Password) > 512 {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	user, err := db.New(a.pool).GetUserByEmail(r.Context(), email)
	if err != nil || !identity.VerifyPassword(user.PasswordHash, req.Password) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	a.issueSession(w, r, pgUUID(user.ID), email, http.StatusOK)
}

func randomToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	hash := sha256.Sum256(b)
	return token, hash[:], nil
}

func (a *Accounts) newAccess(userID, sessionID uuid.UUID) (string, error) {
	token, _, err := randomToken()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.access[token] = accessGrant{userID: userID, sessionID: sessionID, expires: time.Now().Add(accessLifetime)}
	a.mu.Unlock()
	return token, nil
}

func socketIP(r *http.Request) *netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	return &ip
}

func (a *Accounts) issueSession(w http.ResponseWriter, r *http.Request, userID uuid.UUID, email string, status int) {
	refresh, hash, err := randomToken()
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	sessionID := uuid.New()
	agent := r.UserAgent()
	if len(agent) > 256 {
		agent = agent[:256]
	}
	err = db.New(a.pool).CreateSession(r.Context(), db.CreateSessionParams{
		ID: dbUUID(sessionID), UserID: dbUUID(userID), TokenHash: hash,
		IpAddress: socketIP(r), UserAgent: pgtype.Text{String: agent, Valid: agent != ""},
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(refreshLifetime), Valid: true},
	})
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	access, err := a.newAccess(userID, sessionID)
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]any{"user": map[string]string{"id": userID.String(), "email": email}, "accessToken": access, "refreshToken": refresh, "expiresIn": int(accessLifetime.Seconds())})
}

func (a *Accounts) refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(req.RefreshToken)
	if err != nil || len(raw) != 32 {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return
	}
	oldHash := sha256.Sum256(raw)
	q := db.New(a.pool)
	session, err := q.GetSessionByTokenHash(r.Context(), oldHash[:])
	if err != nil || session.RevokedAt.Valid || !session.ExpiresAt.Time.After(time.Now()) {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return
	}
	next, nextHash, err := randomToken()
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	updated, err := q.RotateSessionToken(r.Context(), db.RotateSessionTokenParams{TokenHash: oldHash[:], TokenHash_2: nextHash, ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(refreshLifetime), Valid: true}})
	if err != nil || updated != 1 {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return
	}
	access, err := a.newAccess(pgUUID(session.UserID), pgUUID(session.ID))
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"accessToken": access, "refreshToken": next, "expiresIn": int(accessLifetime.Seconds())})
}

type userContextKey struct{}
type tokenContextKey struct{}

func (a *Accounts) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(header, "Bearer ")
		a.mu.Lock()
		grant, ok := a.access[token]
		if ok && time.Now().After(grant.expires) {
			delete(a.access, token)
			ok = false
		}
		a.mu.Unlock()
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, grant)
		ctx = context.WithValue(ctx, tokenContextKey{}, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func grantFrom(r *http.Request) accessGrant { return r.Context().Value(userContextKey{}).(accessGrant) }
func dbUUID(id uuid.UUID) pgtype.UUID       { return pgtype.UUID{Bytes: [16]byte(id), Valid: true} }
func pgUUID(id pgtype.UUID) uuid.UUID       { return uuid.UUID(id.Bytes) }

func (a *Accounts) me(w http.ResponseWriter, r *http.Request) {
	grant := grantFrom(r)
	user, err := db.New(a.pool).GetUserByID(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	entitlement, err := db.New(a.pool).GetEntitlement(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": grant.userID.String(), "email": user.Email, "recoveryPublicKey": base64.RawURLEncoding.EncodeToString(user.RecoveryPublicKey), "plan": entitlement.Plan, "maxDevices": entitlement.MaxDevices})
}

func (a *Accounts) logout(w http.ResponseWriter, r *http.Request) {
	grant := grantFrom(r)
	if _, err := db.New(a.pool).RevokeSession(r.Context(), db.RevokeSessionParams{ID: dbUUID(grant.sessionID), UserID: dbUUID(grant.userID)}); err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	a.mu.Lock()
	delete(a.access, r.Context().Value(tokenContextKey{}).(string))
	a.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

type deviceRequest struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	OS                  string `json:"os"`
	PublicKey           string `json:"publicKey"`
	EnrollmentSignature string `json:"enrollmentSignature"`
}

func (a *Accounts) registerDevice(w http.ResponseWriter, r *http.Request) {
	grant := grantFrom(r)
	var req deviceRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	deviceID, err := uuid.Parse(req.ID)
	pub, keyErr := base64.RawURLEncoding.DecodeString(req.PublicKey)
	sig, sigErr := base64.RawURLEncoding.DecodeString(req.EnrollmentSignature)
	if err != nil || keyErr != nil || sigErr != nil || len(pub) != 32 || len(sig) != 64 || len(req.Name) == 0 || len(req.Name) > 80 || len(req.OS) == 0 || len(req.OS) > 32 {
		http.Error(w, "invalid device", http.StatusBadRequest)
		return
	}
	user, err := db.New(a.pool).GetUserByID(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	if enrollment.Verify(user.RecoveryPublicKey, grant.userID, deviceID, pub, sig) != nil {
		http.Error(w, "invalid enrollment proof", http.StatusForbidden)
		return
	}
	tx, err := a.pool.BeginTx(r.Context(), pgx.TxOptions{})
	if err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	defer rollbackAccountTx(r.Context(), tx)
	q := db.New(tx)
	entitlement, err := q.GetEntitlementForUpdate(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	count, err := q.CountDevices(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	if count >= int64(entitlement.MaxDevices) {
		http.Error(w, "device limit reached", http.StatusConflict)
		return
	}
	_, err = q.CreateDevice(r.Context(), db.CreateDeviceParams{ID: dbUUID(deviceID), UserID: dbUUID(grant.userID), Name: req.Name, Os: req.OS, PublicKey: pub, EnrollmentSig: sig})
	if err != nil {
		http.Error(w, "device registration failed", http.StatusConflict)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": deviceID.String()})
}

func (a *Accounts) listDevices(w http.ResponseWriter, r *http.Request) {
	grant := grantFrom(r)
	rows, err := db.New(a.pool).ListDevices(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	devices := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		devices = append(devices, map[string]string{"id": pgUUID(row.ID).String(), "name": row.Name, "os": row.Os, "publicKey": base64.RawURLEncoding.EncodeToString(row.PublicKey), "enrollmentSignature": base64.RawURLEncoding.EncodeToString(row.EnrollmentSig)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

func (a *Accounts) revokeDevice(w http.ResponseWriter, r *http.Request) {
	grant := grantFrom(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid device", http.StatusBadRequest)
		return
	}
	changed, err := db.New(a.pool).RevokeDevice(r.Context(), db.RevokeDeviceParams{ID: dbUUID(id), UserID: dbUUID(grant.userID)})
	if err != nil {
		http.Error(w, "device registry unavailable", http.StatusServiceUnavailable)
		return
	}
	if changed == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
