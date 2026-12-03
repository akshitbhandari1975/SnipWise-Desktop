-- Google sign-in maps a verified, stable OpenID Connect subject to the same
-- SnipWise user and device roster. Drive tokens remain in OS credential storage.
CREATE TABLE google_identities (
    user_id     UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    subject     TEXT NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT google_identities_subject_length CHECK (char_length(subject) BETWEEN 1 AND 255)
);
