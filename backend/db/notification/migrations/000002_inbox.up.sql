BEGIN;

-- The inbox in the app: a short version of what we emailed, or of what only
-- the app shows, in English and Swahili. kind is the app's filter; rows
-- without one were email only, from before, and stay out of the inbox.
ALTER TABLE notifications
    ADD COLUMN kind     text CHECK (kind IN ('money', 'loans', 'security')),
    ADD COLUMN title    text NOT NULL DEFAULT '',
    ADD COLUMN body     text NOT NULL DEFAULT '',
    ADD COLUMN title_sw text NOT NULL DEFAULT '',
    ADD COLUMN body_sw  text NOT NULL DEFAULT '',
    -- where tapping it goes in the app: loan:<id>, account:<id>, or nothing
    ADD COLUMN link     text NOT NULL DEFAULT '',
    ADD COLUMN read_at  timestamptz;

-- A customer's inbox, newest first, and what they haven't read.
CREATE INDEX notifications_inbox_idx ON notifications (user_id, sent_at DESC, event_id) WHERE kind IS NOT NULL;
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE kind IS NOT NULL AND read_at IS NULL;

COMMIT;
