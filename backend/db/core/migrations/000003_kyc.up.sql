BEGIN;

-- The files a customer uploads to prove who they are. The bytes live in the
-- document store; this is what we know about them. A new upload never
-- replaces an old one: the whole history stays.
CREATE TABLE kyc_documents (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id  uuid        NOT NULL REFERENCES customers (id),
    doc_type     text        NOT NULL CHECK (doc_type IN (
        'national_id', 'passport', 'driving_licence', 'selfie', 'proof_of_address'
    )),
    -- the file's name in the document store: random, never the uploader's
    storage_key  text        NOT NULL UNIQUE,
    content_type text        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'application/pdf')),
    size_bytes   integer     NOT NULL CHECK (size_bytes BETWEEN 1 AND 5242880), -- 5 MiB
    -- so anyone can check later that the file is the one that was reviewed
    sha256       bytea       NOT NULL CHECK (length(sha256) = 32),
    uploaded_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX kyc_documents_customer_id_idx ON kyc_documents (customer_id, uploaded_at);

-- Every decision a KYC officer makes, with their reason.
CREATE TABLE kyc_reviews (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id       uuid        NOT NULL REFERENCES customers (id),
    decision          text        NOT NULL CHECK (decision IN ('approved', 'rejected', 'more_info')),
    reason            text        NOT NULL DEFAULT '' CHECK (length(reason) <= 1000),
    risk_rating       text        CHECK (risk_rating IN ('low', 'medium', 'high')),
    -- the auth service's staff member: whoever signed in, never a name typed in
    reviewer_staff_id uuid        NOT NULL,
    decided_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (decision = 'approved' OR reason <> ''),
    CHECK ((decision = 'approved') = (risk_rating IS NOT NULL))
);

CREATE INDEX kyc_reviews_customer_id_idx ON kyc_reviews (customer_id, decided_at);

-- Documents and decisions are evidence: added, never changed or removed.
-- The triggers stop even the owner; the grants stop the app.
CREATE FUNCTION forbid_changes() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;

CREATE TRIGGER kyc_documents_append_only
    BEFORE UPDATE OR DELETE ON kyc_documents
    FOR EACH ROW EXECUTE FUNCTION forbid_changes();

CREATE TRIGGER kyc_reviews_append_only
    BEFORE UPDATE OR DELETE ON kyc_reviews
    FOR EACH ROW EXECUTE FUNCTION forbid_changes();

REVOKE UPDATE, DELETE ON kyc_documents, kyc_reviews FROM core_app;

COMMIT;
