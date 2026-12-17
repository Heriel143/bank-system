-- name: InsertNotification :execrows
-- Inserts nothing, and returns 0, when the event was handled before.
INSERT INTO notifications (event_id, user_id, recipient, subject, kind, title, body, title_sw, body_sw, link, sent_at)
VALUES (
    sqlc.arg(event_id), sqlc.arg(user_id), sqlc.arg(recipient), sqlc.arg(subject), sqlc.narg(kind),
    sqlc.arg(title), sqlc.arg(body), sqlc.arg(title_sw), sqlc.arg(body_sw), sqlc.arg(link), sqlc.arg(sent_at)
)
ON CONFLICT (event_id) DO NOTHING;

-- name: InsertDeadLetter :exec
INSERT INTO dead_letters (stream, seq, subject, payload, error, deliveries)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (stream, seq) DO NOTHING;

-- name: ListDeadLetters :many
SELECT * FROM dead_letters
WHERE replayed_at IS NULL
ORDER BY failed_at;

-- name: MarkReplayed :exec
UPDATE dead_letters SET replayed_at = now()
WHERE stream = $1 AND seq = $2;

-- name: ListInbox :many
-- A page of a customer's inbox, newest first, after the cursor's row. kind
-- NULL is every kind.
SELECT event_id, kind, title, body, title_sw, body_sw, link, sent_at, read_at
FROM notifications
WHERE user_id = sqlc.arg(user_id)
  AND kind IS NOT NULL
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(after_at)::timestamptz IS NULL
       OR (sent_at, event_id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY sent_at DESC, event_id DESC
LIMIT sqlc.arg(page_size);

-- name: CountUnread :one
SELECT count(*) FROM notifications
WHERE user_id = $1 AND kind IS NOT NULL AND read_at IS NULL;

-- name: MarkRead :execrows
-- Some of a customer's notifications, or every one when ids is NULL.
UPDATE notifications SET read_at = now()
WHERE user_id = sqlc.arg(user_id) AND kind IS NOT NULL AND read_at IS NULL
  AND (sqlc.narg(ids)::uuid[] IS NULL OR event_id = ANY (sqlc.narg(ids)::uuid[]));
