-- A recovery-derived public key authorizes new devices without sending the
-- recovery phrase or vault key to the control plane. Legacy nullable rows are
-- permitted so the migration can apply to existing development data; new
-- account registration requires a 32-byte key in the API.
ALTER TABLE users ADD COLUMN recovery_public_key bytea;
ALTER TABLE users ADD CONSTRAINT users_recovery_public_key_length
    CHECK (recovery_public_key IS NULL OR octet_length(recovery_public_key) = 32);

ALTER TABLE devices ADD COLUMN enrollment_sig bytea;
ALTER TABLE devices ADD CONSTRAINT devices_enrollment_sig_length
    CHECK (enrollment_sig IS NULL OR octet_length(enrollment_sig) = 64);
