-- User feature permissions, SSH and remote login; existing admins can still log in remotely as before
ALTER TABLE users ADD COLUMN perms jsonb NOT NULL DEFAULT '{}';
UPDATE users SET perms = '{"remote": true}' WHERE role = 'admin';
