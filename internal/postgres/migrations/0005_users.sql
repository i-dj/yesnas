ALTER TABLE users
    ADD role      text NOT NULL DEFAULT 'admin' CHECK (role IN ('admin', 'member')),
    ADD enabled   boolean NOT NULL DEFAULT true,
    ADD last_at   timestamptz,
    ADD last_from text NOT NULL DEFAULT '';

CREATE UNIQUE INDEX users_name_lower ON users (lower(name));
