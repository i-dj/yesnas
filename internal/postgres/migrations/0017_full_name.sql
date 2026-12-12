-- The user's full name, which may be written in Chinese; the username is still for the system account
ALTER TABLE users ADD COLUMN full_name text NOT NULL DEFAULT '';
