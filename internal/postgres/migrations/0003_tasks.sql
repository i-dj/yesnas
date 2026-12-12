-- Background tasks; progress is kept in memory only
CREATE TABLE tasks (
    id         bigint PRIMARY KEY,
    key        text NOT NULL, -- identifier of a task that can be observed again; empty for a one-off operation
    source     text NOT NULL,
    name       text NOT NULL,
    detail     text NOT NULL,
    state      text NOT NULL CHECK (state IN ('run', 'done', 'fail')),
    error      text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz
);
