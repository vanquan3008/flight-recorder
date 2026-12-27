-- Two-step sign-in. The secret is stored encrypted; a row with a secret but no enabled time is a setup
-- that was started and not confirmed.
BEGIN;

ALTER TABLE users
    ADD COLUMN totp_secret text,
    ADD COLUMN totp_started_at timestamptz,
    ADD COLUMN totp_enabled_at timestamptz,
    ADD COLUMN totp_last_step bigint NOT NULL DEFAULT 0,
    -- Wrong codes in a row; reaching the limit locks the second step for a while.
    ADD COLUMN totp_failures integer NOT NULL DEFAULT 0,
    ADD COLUMN totp_locked_until timestamptz,
    ADD CONSTRAINT users_totp_enabled_has_secret CHECK (totp_enabled_at IS NULL OR totp_secret IS NOT NULL);

-- Single-use codes for a lost device. Only their digests are stored.
CREATE TABLE mfa_recovery_codes (
    user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    used_at   timestamptz,
    PRIMARY KEY (user_id, code_hash)
);

COMMIT;
