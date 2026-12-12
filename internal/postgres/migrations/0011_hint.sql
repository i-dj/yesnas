-- Logs for failures get a cause and a suggested fix
ALTER TABLE events ADD COLUMN hint text NOT NULL DEFAULT '';
