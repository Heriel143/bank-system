-- name: InsertDocument :one
INSERT INTO kyc_documents (customer_id, doc_type, storage_key, content_type, size_bytes, sha256)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListDocuments :many
SELECT * FROM kyc_documents
WHERE customer_id = $1
ORDER BY uploaded_at, id;

-- name: GetDocument :one
SELECT * FROM kyc_documents
WHERE id = $1 AND customer_id = $2;

-- name: DocumentTypes :many
-- The kinds of document a customer has uploaded, at least once.
SELECT DISTINCT doc_type FROM kyc_documents
WHERE customer_id = $1;

-- name: InsertReview :one
INSERT INTO kyc_reviews (customer_id, decision, reason, risk_rating, reviewer_staff_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListReviews :many
SELECT * FROM kyc_reviews
WHERE customer_id = $1
ORDER BY decided_at, id;
