BEGIN;
DROP TABLE withdrawal_misses;
DROP TABLE withdrawals;
DELETE FROM customer_limits WHERE channel = 'cash';
ALTER TABLE customer_limits DROP CONSTRAINT customer_limits_channel_check;
ALTER TABLE customer_limits ADD CONSTRAINT customer_limits_channel_check
    CHECK (channel IN ('transfer', 'tips', 'bill'));
ALTER TABLE account_products DROP COLUMN cash_fee;
COMMIT;
