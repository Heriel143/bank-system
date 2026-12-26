-- Support: a person answered the customer's chat, or will. Its own kind, so
-- the inbox can tell it from money and security.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('money', 'loans', 'security', 'support'));
