BEGIN;
DROP INDEX notifications_unread_idx;
DROP INDEX notifications_inbox_idx;
ALTER TABLE notifications
    DROP COLUMN kind, DROP COLUMN title, DROP COLUMN body, DROP COLUMN title_sw,
    DROP COLUMN body_sw, DROP COLUMN link, DROP COLUMN read_at;
COMMIT;
