CREATE TABLE library (
    lib      text NOT NULL, -- photos media
    path     text NOT NULL,
    size     bigint NOT NULL,
    mtime    bigint NOT NULL,
    added    bigint NOT NULL,
    taken    bigint NOT NULL,
    info     jsonb NOT NULL,
    fav      boolean NOT NULL DEFAULT false,
    album    text NOT NULL DEFAULT '',
    watched  boolean NOT NULL DEFAULT false,
    position double precision NOT NULL DEFAULT 0,
    PRIMARY KEY (lib, path)
);
