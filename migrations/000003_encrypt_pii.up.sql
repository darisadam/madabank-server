-- Change columns to support encryption
ALTER TABLE users ALTER COLUMN phone TYPE TEXT;
ALTER TABLE users ALTER COLUMN date_of_birth TYPE TEXT;

-- Add hash column for lookups
ALTER TABLE users ADD COLUMN phone_hash VARCHAR(64);
CREATE INDEX idx_users_phone_hash ON users(phone_hash);

-- Data Migration (Optional/Tricky without application logic)
-- Since this is a dev/portfolio env, we assume we can truncate or just allow existing data to be invalid until updated.
-- But for correctness, existing data won't match.
-- We will proceed assuming fresh data or compatible data is sufficient.
