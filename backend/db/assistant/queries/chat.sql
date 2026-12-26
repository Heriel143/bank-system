-- name: OpenConversation :one
-- The customer's chat that isn't closed, if there is one.
SELECT * FROM conversations WHERE customer_id = $1 AND status <> 'closed';

-- name: GetConversation :one
SELECT * FROM conversations WHERE id = $1;

-- name: GetConversationForUpdate :one
SELECT * FROM conversations WHERE id = $1 FOR UPDATE;

-- name: CreateConversation :one
-- Does nothing if the customer already has an open chat: the unique index
-- decides, so two first messages at once make one chat.
INSERT INTO conversations (id, customer_id, locale)
VALUES ($1, $2, $3)
ON CONFLICT (customer_id) WHERE status <> 'closed' DO NOTHING
RETURNING *;

-- name: SetConversationLocale :exec
UPDATE conversations SET locale = $2, updated_at = now() WHERE id = $1;

-- name: SetConversationStatus :one
UPDATE conversations
SET status = $2, updated_at = now(), closed_at = CASE WHEN $2 = 'closed' THEN now() END
WHERE id = $1
RETURNING *;

-- name: TouchConversation :exec
UPDATE conversations SET updated_at = now() WHERE id = $1;

-- name: InsertMessage :one
INSERT INTO messages (id, conversation_id, role, text, cards, actions, staff_id, staff_name, trace, client_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: MessageByClientKey :one
SELECT * FROM messages WHERE conversation_id = $1 AND client_key = $2;

-- name: ReplyAfter :one
-- The first answer after a customer's message: what a resend gets back.
SELECT * FROM messages
WHERE conversation_id = $1 AND created_at >= $2 AND role IN ('assistant', 'system') AND id <> $3
ORDER BY created_at
LIMIT 1;

-- name: Messages :many
SELECT * FROM messages WHERE conversation_id = $1 ORDER BY created_at, id;

-- name: RecentMessages :many
-- The last few, newest first: the model's memory of the chat.
SELECT * FROM messages WHERE conversation_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2;

-- name: DropOldTraces :execrows
UPDATE messages SET trace = NULL WHERE trace IS NOT NULL AND created_at < $1;

-- name: DropClosedConversations :execrows
DELETE FROM conversations WHERE status = 'closed' AND closed_at < $1;

-- name: InsertOutboxEvent :exec
-- Must run in the transaction that made the event happen.
INSERT INTO outbox (event_id, subject, payload, trace_context)
VALUES ($1, $2, $3, $4);
