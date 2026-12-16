BEGIN;
DROP TABLE phone_challenges;
DROP TABLE devices;
DROP TABLE customer_pins;
-- Customers who signed up with a PIN have no password: give them an unusable one.
UPDATE users SET password_hash = '!' WHERE password_hash IS NULL;
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;
COMMIT;
