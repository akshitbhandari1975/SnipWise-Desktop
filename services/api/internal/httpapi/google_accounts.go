package httpapi

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/snipwise/api/internal/db"
	"github.com/snipwise/api/internal/identity"
	"github.com/snipwise/pkg/enrollment"
)

type googleLoginRequest struct {
	IDToken           string `json:"idToken"`
	RecoveryPublicKey string `json:"recoveryPublicKey,omitempty"`
	RecoverySignature string `json:"recoverySignature,omitempty"`
}

// googleLogin accepts a Google identity assertion, not a Drive credential.
// Drive access and refresh tokens stay on the user's device.
func (a *Accounts) googleLogin(w http.ResponseWriter, r *http.Request) {
	if a.google == nil {
		http.Error(w, "Google sign-in is not configured", http.StatusServiceUnavailable)
		return
	}
	var req googleLoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	google, err := a.google.Verify(r.Context(), req.IDToken)
	if err != nil {
		http.Error(w, "invalid Google sign-in", http.StatusUnauthorized)
		return
	}
	google.Email = normalizeEmail(google.Email)
	if google.Email == "" || len(google.Subject) == 0 || len(google.Subject) > 255 {
		http.Error(w, "invalid Google identity", http.StatusUnauthorized)
		return
	}
	q := db.New(a.pool)
	linked, err := q.GetUserByGoogleSubject(r.Context(), google.Subject)
	if err == nil {
		a.issueSession(w, r, pgUUID(linked.ID), linked.Email, http.StatusOK)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	pub, pubErr := base64.RawURLEncoding.DecodeString(req.RecoveryPublicKey)
	sig, sigErr := base64.RawURLEncoding.DecodeString(req.RecoverySignature)
	if pubErr != nil || len(pub) != ed25519.PublicKeySize {
		http.Error(w, "recovery phrase required to create or link a vault", http.StatusPreconditionRequired)
		return
	}
	if sigErr != nil || len(sig) != ed25519.SignatureSize || enrollment.VerifyGoogleLink(pub, google.Subject, sig) != nil {
		http.Error(w, "invalid recovery proof", http.StatusForbidden)
		return
	}
	tx, err := a.pool.BeginTx(r.Context(), pgx.TxOptions{})
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	defer rollbackAccountTx(r.Context(), tx)
	q = db.New(tx)
	user, err := q.GetUserByEmail(r.Context(), google.Email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Google-only accounts retain an unusable random password hash while the
		// existing users table still requires one. No password is disclosed.
		randomPassword := make([]byte, 32)
		if _, err := rand.Read(randomPassword); err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		hash, err := identity.HashPassword(base64.RawURLEncoding.EncodeToString(randomPassword))
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		created, err := q.CreateUser(r.Context(), db.CreateUserParams{Email: google.Email, PasswordHash: hash, RecoveryPublicKey: pub})
		if err != nil {
			googleAccountWriteError(w, err)
			return
		}
		if err := q.CreateEntitlement(r.Context(), db.CreateEntitlementParams{UserID: created.ID, MaxDevices: a.maxDevices}); err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		user.ID, user.Email, user.RecoveryPublicKey = created.ID, created.Email, created.RecoveryPublicKey
	case err != nil:
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	case !bytes.Equal(user.RecoveryPublicKey, pub):
		// Email is mutable; recovery proof is the account-link authority.
		http.Error(w, "this email belongs to another vault; use its recovery phrase", http.StatusConflict)
		return
	}
	if err := q.CreateGoogleIdentity(r.Context(), db.CreateGoogleIdentityParams{UserID: user.ID, Subject: google.Subject}); err != nil {
		googleAccountWriteError(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	a.issueSession(w, r, pgUUID(user.ID), user.Email, http.StatusOK)
}

func googleAccountWriteError(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		http.Error(w, "Google identity or email is already linked", http.StatusConflict)
		return
	}
	http.Error(w, "account unavailable", http.StatusServiceUnavailable)
}

// googleLink authorizes Drive for the currently signed-in vault. The Google
// email must match, and its subject is bound by a recovery-key signature.
func (a *Accounts) googleLink(w http.ResponseWriter, r *http.Request) {
	if a.google == nil {
		http.Error(w, "Google sign-in is not configured", http.StatusServiceUnavailable)
		return
	}
	var req googleLoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	google, err := a.google.Verify(r.Context(), req.IDToken)
	if err != nil {
		http.Error(w, "invalid Google sign-in", http.StatusUnauthorized)
		return
	}
	google.Email = normalizeEmail(google.Email)
	if google.Email == "" || google.Subject == "" || len(google.Subject) > 255 {
		http.Error(w, "invalid Google identity", http.StatusUnauthorized)
		return
	}
	grant := grantFrom(r)
	q := db.New(a.pool)
	user, err := q.GetUserByID(r.Context(), dbUUID(grant.userID))
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	if google.Email != user.Email {
		http.Error(w, "choose the Google account with your SnipWise email", http.StatusConflict)
		return
	}
	pub, pubErr := base64.RawURLEncoding.DecodeString(req.RecoveryPublicKey)
	sig, sigErr := base64.RawURLEncoding.DecodeString(req.RecoverySignature)
	if pubErr != nil || sigErr != nil || !bytes.Equal(pub, user.RecoveryPublicKey) || enrollment.VerifyGoogleLink(user.RecoveryPublicKey, google.Subject, sig) != nil {
		http.Error(w, "invalid recovery proof", http.StatusForbidden)
		return
	}
	linked, err := q.GetUserByGoogleSubject(r.Context(), google.Subject)
	if err == nil {
		if pgUUID(linked.ID) != grant.userID {
			http.Error(w, "Google account belongs to another vault", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := q.CreateGoogleIdentity(r.Context(), db.CreateGoogleIdentityParams{UserID: user.ID, Subject: google.Subject}); err != nil {
		googleAccountWriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
