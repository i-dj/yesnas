-- Two-step verification; an empty totp means it is off
ALTER TABLE users
    ADD totp      bytea,
    ADD totp_step bigint NOT NULL DEFAULT 0, -- the code used last time, which cannot be used again
    ADD recovery  bytea; -- SHA-256 of the recovery codes
