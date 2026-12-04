-- A line of its own words, when its transaction's description doesn't fit
-- every side: in a transfer, the sender reads "Transfer to", the recipient
-- "Transfer from", and the fee line "Transfer fee". Statements show the memo
-- when there is one. Nullable, with no default: no rewrite of the ledger.
ALTER TABLE entries ADD COLUMN memo text CHECK (memo IS NULL OR length(memo) BETWEEN 1 AND 200);
