BEGIN;
DROP TABLE IF EXISTS payments, customer_limits;
ALTER TABLE account_products DROP COLUMN IF EXISTS tips_fee, DROP COLUMN IF EXISTS bill_fee;
COMMIT;
