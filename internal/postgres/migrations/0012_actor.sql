-- The log records who did it; empty when the system did it itself
ALTER TABLE events ADD COLUMN actor text NOT NULL DEFAULT '';
