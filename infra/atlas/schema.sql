-- Snipwise control-plane schema (Postgres 16).
--
-- This schema is metadata ONLY. There is no table here that can hold clipboard
-- content, and adding one would break the core promise in PROJECT.md §4.2.
-- What the server legitimately knows: who the user is, which devices they
-- paired, what their plan allows, and how many bytes they have written.
--
-- This file is the declarative source used by `task migrate:diff`. The applied
-- migrations live in infra/atlas/migrations.

CREATE TABLE users (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email        TEXT        NOT NULL,
    -- Argon2id. Never a bare hash of the password, and never reversible.
    password_hash TEXT       NOT NULL,
    -- A recovery-seed-derived Ed25519 key authorizes device enrollment.
    -- The recovery seed and vault key never reach this database.
    recovery_public_key BYTEA,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT users_email_unique UNIQUE (email),
    CONSTRAINT users_recovery_public_key_length CHECK (recovery_public_key IS NULL OR octet_length(recovery_public_key) = 32)
);

-- Google is an optional identity provider for the same SnipWise account.
-- The stable Google subject, never the mutable email address, identifies it.
-- Drive refresh tokens stay on the device and are not stored here.
CREATE TABLE google_identities (
    user_id     UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    subject     TEXT NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT google_identities_subject_length CHECK (char_length(subject) BETWEEN 1 AND 255)
);

-- Refresh tokens are stored hashed and rotated on every use. A stolen database
-- yields no usable session, and replay of a consumed token is detectable.
CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 of the opaque token. The plaintext exists only in the response.
    token_hash   BYTEA       NOT NULL,
    -- Recorded so a login from a new network is visible to the user.
    ip_address   INET,
    user_agent   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,

    CONSTRAINT sessions_token_hash_unique UNIQUE (token_hash)
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at) WHERE revoked_at IS NULL;

-- A device is identified by its Ed25519 public key. The private key is
-- generated on the device and never transmitted, so a database breach does not
-- let an attacker author ops that verify.
CREATE TABLE devices (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT        NOT NULL,
    os           TEXT        NOT NULL,
    public_key   BYTEA       NOT NULL,
    -- Signed by the account's recovery key over user/device IDs and public key.
    enrollment_sig BYTEA,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    paired_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at   TIMESTAMPTZ,

    CONSTRAINT devices_public_key_unique UNIQUE (public_key),
    CONSTRAINT devices_public_key_length CHECK (octet_length(public_key) = 32),
    CONSTRAINT devices_enrollment_sig_length CHECK (enrollment_sig IS NULL OR octet_length(enrollment_sig) = 64)
);

CREATE INDEX devices_user_id_idx ON devices (user_id) WHERE revoked_at IS NULL;

-- The server's authority over a user. Devices and retention are the only hard
-- meters, because they are the only ones measurable without decrypting
-- anything. max_bytes is enforced only on the paid tier, where blob uploads are
-- proxied and therefore countable.
CREATE TABLE entitlements (
    user_id            UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    plan               TEXT        NOT NULL DEFAULT 'free',
    max_devices        INTEGER     NOT NULL DEFAULT 1,
    retention_days     INTEGER     NOT NULL DEFAULT 30,
    max_bytes          BIGINT,
    ai_actions         BOOLEAN     NOT NULL DEFAULT false,
    semantic_search    BOOLEAN     NOT NULL DEFAULT false,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT entitlements_plan_valid CHECK (plan IN ('free', 'pro', 'teams')),
    CONSTRAINT entitlements_devices_positive CHECK (max_devices >= 1),
    CONSTRAINT entitlements_retention_positive CHECK (retention_days >= 1),
    -- The free tier must NOT carry a byte cap. The server cannot see bytes in
    -- the user's own Drive, so any cap we wrote here would be unenforceable
    -- and the client would have to display a limit the server never checks.
    -- Written as an implication: max_bytes set => not free.
    CONSTRAINT entitlements_bytes_claimable CHECK (max_bytes IS NULL OR plan <> 'free')
);

-- Content-addressed blob metadata. The hash, never the content.
CREATE TABLE blobs (
    hash         BYTEA       NOT NULL,
    user_id      UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider     TEXT        NOT NULL,
    storage_key  TEXT        NOT NULL,
    byte_size    BIGINT      NOT NULL,
    refcount     INTEGER     NOT NULL DEFAULT 1,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT blobs_pk PRIMARY KEY (hash, user_id),
    CONSTRAINT blobs_size_positive CHECK (byte_size > 0),
    CONSTRAINT blobs_provider_valid CHECK (provider IN ('drive', 'webdav', 's3', 'r2', 'localfs'))
);

CREATE INDEX blobs_user_id_idx ON blobs (user_id);

-- Op index: enough to filter by date, type and size for the console's
-- non-sensitive filters, and nothing more. There is deliberately no column
-- for content; the ciphertext is addressed in the user's own object store and
-- this table only says how big it is.
CREATE TABLE ops_index (
    -- TEXT, not UUID. Op ids are ULIDs (see pkg/op.Op.ID): 26 chars of
    -- Crockford base32. A UUID column rejects every real op id, and casting
    -- to UUID would silently rewrite the id, breaking the Ed25519 signature
    -- that covers it. The relay must store the id exactly as signed.
    op_id       TEXT        NOT NULL CHECK (op_id ~ '^[0-9A-HJKMNP-TV-Z]{26}$'),
    user_id     UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id   UUID        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    -- entity_id is a UUID (pkg/op.Op.Entity), unlike the op's own id.
    entity_id   UUID        NOT NULL,
    kind        TEXT        NOT NULL,
    lamport     BIGINT      NOT NULL,
    byte_size   BIGINT      NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT ops_index_pk PRIMARY KEY (user_id, op_id),
    CONSTRAINT ops_index_kind_valid CHECK (kind IN ('create', 'edit', 'trash', 'pin', 'move', 'rename')),
    CONSTRAINT ops_index_size_nonneg CHECK (byte_size >= 0)
);

-- Indexes matching the console's list query: one user's ops, newest first.
CREATE INDEX ops_index_user_created_idx ON ops_index (user_id, created_at DESC);
CREATE INDEX ops_index_user_entity_idx ON ops_index (user_id, entity_id);

-- Where each device's segment chain has got to. The head is the commit
-- marker, so a device can always tell whether it has everything.
CREATE TABLE sync_heads (
    user_id          UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id        UUID        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    lamport          BIGINT      NOT NULL,
    latest_segment   TEXT        NOT NULL,
    segment_seq      BIGINT      NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT sync_heads_pk PRIMARY KEY (user_id, device_id)
);

CREATE TABLE billing (
    user_id              UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    stripe_customer_id   TEXT UNIQUE,
    stripe_subscription_id TEXT UNIQUE,
    plan                 TEXT        NOT NULL DEFAULT 'free',
    status               TEXT        NOT NULL DEFAULT 'inactive',
    current_period_end   TIMESTAMPTZ,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Counters the server can trust because it issued them itself: device count
-- and retention window. Byte usage is tracked in blobs.byte_size, not here.
CREATE TABLE usage_counters (
    user_id         UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    period_start    DATE        NOT NULL,
    devices         INTEGER     NOT NULL DEFAULT 0,
    ops             BIGINT      NOT NULL DEFAULT 0,
    bytes_written   BIGINT      NOT NULL DEFAULT 0,

    CONSTRAINT usage_counters_pk PRIMARY KEY (user_id, period_start)
);

-- Phase 7. Declared now so the phase 6 migration does not have to reshape a
-- live table, but nothing writes to these yet.
CREATE TABLE orgs (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE vaults (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     UUID        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
    id         BIGSERIAL PRIMARY KEY,
    org_id     UUID        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    actor_id   UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    action     TEXT        NOT NULL,
    target     TEXT        NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX audit_log_org_time_idx ON audit_log (org_id, occurred_at DESC);
