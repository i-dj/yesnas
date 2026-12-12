CREATE TABLE search (
    path  text PRIMARY KEY,
    name  text NOT NULL, -- lowercase
    dir   boolean NOT NULL,
    size  bigint NOT NULL,
    mtime bigint NOT NULL,
    todo  smallint NOT NULL, -- 0 nothing to do, 1 read text, 2 recognize image
    body  text NOT NULL DEFAULT '',
    norm  text NOT NULL DEFAULT '', -- body in lowercase, whitespace removed
    vec   bytea -- vector of the image
);
CREATE INDEX search_todo ON search (todo, mtime DESC) WHERE todo > 0;
