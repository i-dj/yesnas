CREATE TABLE users (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    salt       bytea NOT NULL,
    hash       bytea NOT NULL, -- PBKDF2-SHA256
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Only a digest of the token is stored, so a database leak cannot be used to log in directly
CREATE TABLE sessions (
    token      bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
