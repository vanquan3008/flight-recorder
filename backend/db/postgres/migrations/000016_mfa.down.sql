-- Turns two-step sign-in off for everyone: accounts sign in with their password alone again.
BEGIN;

DROP TABLE IF EXISTS mfa_recovery_codes;
ALTER TABLE users DROP CONSTRAINT users_totp_enabled_has_secret, DROP COLUMN totp_secret, DROP COLUMN totp_started_at, DROP COLUMN totp_enabled_at,
    DROP COLUMN totp_last_step, DROP COLUMN totp_failures, DROP COLUMN totp_locked_until;

COMMIT;
