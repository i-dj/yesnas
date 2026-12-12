-- Who started the task; members only see their own
ALTER TABLE tasks ADD COLUMN by_name text NOT NULL DEFAULT '';
