-- AI space analysis and weekly run report
CREATE TABLE advice (
    at   timestamptz NOT NULL,
    kind text NOT NULL CHECK (kind IN ('clean', 'week')),
    data jsonb NOT NULL,
    PRIMARY KEY (kind, at)
);
