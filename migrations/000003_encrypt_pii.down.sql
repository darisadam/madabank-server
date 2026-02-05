ALTER TABLE users DROP COLUMN phone_hash;
-- Reverting types is risky if data is longer, but for rollback:
-- We can cast back if valid, but encrypted data usually won't fit/parse.
-- Simply dropping the hash column is the main schema revert.
-- We leave columns as TEXT because VARCHAR/DATE can be TEXT compatible, but going back from Encrypted Text to Date requires decryption.
-- This partial rollback is acceptable for this context.
