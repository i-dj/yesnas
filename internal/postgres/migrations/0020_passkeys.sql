-- Passkeys: each belongs to one user and works only on the domain it was made on
CREATE TABLE passkeys (
    id         bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    name       text NOT NULL,
    rp         text NOT NULL,
    data       jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    used_at    timestamptz
);
CREATE INDEX passkeys_user ON passkeys (user_id);
