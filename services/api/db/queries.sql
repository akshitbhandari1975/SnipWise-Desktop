-- SnipWise control-plane queries. No clipboard content belongs here.

-- name: CreateUser :one
INSERT INTO users (email, password_hash, recovery_public_key)
VALUES ($1, $2, $3)
RETURNING id, email, recovery_public_key;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, recovery_public_key
FROM users WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, recovery_public_key
FROM users WHERE id = $1;

-- name: GetUserByGoogleSubject :one
SELECT users.id, users.email, users.recovery_public_key
FROM users JOIN google_identities ON google_identities.user_id = users.id
WHERE google_identities.subject = $1;

-- name: CreateGoogleIdentity :exec
INSERT INTO google_identities (user_id, subject) VALUES ($1, $2);

-- name: UpdateUserEmail :exec
UPDATE users SET email = $2, updated_at = now() WHERE id = $1;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;

-- name: CreateEntitlement :exec
INSERT INTO entitlements (user_id, max_devices)
VALUES ($1, $2);

-- name: GetEntitlement :one
SELECT user_id, plan, max_devices, retention_days
FROM entitlements WHERE user_id = $1;

-- name: GetEntitlementForUpdate :one
SELECT user_id, plan, max_devices, retention_days
FROM entitlements WHERE user_id = $1 FOR UPDATE;

-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, token_hash, ip_address, user_agent, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetSessionByTokenHash :one
SELECT id, user_id, expires_at, revoked_at
FROM sessions WHERE token_hash = $1;

-- name: RotateSessionToken :execrows
UPDATE sessions
SET token_hash = $2, last_used_at = now(), expires_at = $3
WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now();

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: CreateDevice :one
INSERT INTO devices (id, user_id, name, os, public_key, enrollment_sig)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, name, os, public_key, enrollment_sig, paired_at;

-- name: ListDevices :many
SELECT id, name, os, public_key, enrollment_sig, paired_at
FROM devices WHERE user_id = $1 AND revoked_at IS NULL ORDER BY paired_at;

-- name: CountDevices :one
SELECT count(*) FROM devices WHERE user_id = $1 AND revoked_at IS NULL;

-- name: RevokeDevice :execrows
UPDATE devices SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;
