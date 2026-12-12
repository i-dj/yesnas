-- Resource averages, one row per minute
CREATE TABLE metrics_minute (
    at    timestamptz PRIMARY KEY,
    cpu   real NOT NULL, -- %
    mem   real NOT NULL, -- GiB
    down  real NOT NULL, -- Mbps
    up    real NOT NULL,
    read  real NOT NULL, -- MB/s
    write real NOT NULL,
    temp  real NOT NULL  -- °C
);

-- System activity
CREATE TABLE events (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    level   text NOT NULL CHECK (level IN ('info', 'ok', 'warn', 'error')),
    source  text NOT NULL,
    message text NOT NULL
);
CREATE INDEX events_at ON events (at);
