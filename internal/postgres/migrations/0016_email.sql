-- User email: the account details are sent there when an account is created
ALTER TABLE users ADD COLUMN email text NOT NULL DEFAULT '';
