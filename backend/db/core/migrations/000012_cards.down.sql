BEGIN;
DROP TABLE IF EXISTS cards;
DELETE FROM customer_limits WHERE channel = 'card';
ALTER TABLE customer_limits DROP CONSTRAINT customer_limits_channel_check;
ALTER TABLE customer_limits ADD CONSTRAINT customer_limits_channel_check
    CHECK (channel IN ('transfer', 'tips', 'bill', 'cash'));
ALTER TABLE account_products DROP COLUMN IF EXISTS card_fee;
COMMIT;
