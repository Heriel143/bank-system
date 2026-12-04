BEGIN;
DROP TABLE job_runs;
DROP TABLE account_charges;
DROP TABLE interest_accruals;
DROP TABLE beneficiaries;
DROP TABLE transfers;
ALTER TABLE accounts DROP COLUMN last_activity_at;
ALTER TABLE account_products DROP COLUMN monthly_fee, DROP COLUMN transfer_fee, DROP COLUMN daily_transfer_limit;
COMMIT;
