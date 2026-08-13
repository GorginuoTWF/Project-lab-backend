-- A confirmation record (company_certifications) can now have exactly one
-- attached file: the actual certificate or statement-of-non-compliance
-- that backs the status/evidence_source claim. The DB never stores file
-- bytes, only a path plus metadata — the bytes live on disk under a
-- storage root the server is configured with (see certificate_documents.go),
-- outside the repo for anything uploaded through the app. The exception is
-- the demo-evidence/ folder, which is committed on purpose so the five
-- generated SAMPLE certificates ship with the repo (see migration 0012).
--
-- The checksum is not decorative: it is computed once at upload time and
-- never recomputed automatically, so if the file on disk is ever swapped
-- or corrupted independently of the app, a checksum re-check will disagree
-- with what's on file and expose the tamper — see docs/COMPLIANCE_RISK.md.
ALTER TABLE company_certifications
    ADD COLUMN document_path TEXT,
    ADD COLUMN document_mime_type TEXT,
    ADD COLUMN document_size_bytes BIGINT,
    ADD COLUMN document_sha256 TEXT,
    ADD COLUMN document_uploaded_by INTEGER REFERENCES users(id),
    ADD COLUMN document_uploaded_at TIMESTAMPTZ;

-- All-or-nothing: a row either has a complete file record, or none of it.
-- Prevents a half-filled state (e.g. a path with no checksum) from ever
-- being written, since the checksum is meant to be trustworthy evidence,
-- not an optional extra.
ALTER TABLE company_certifications
    ADD CONSTRAINT company_certifications_document_all_or_nothing
    CHECK (
        (document_path IS NULL AND document_mime_type IS NULL AND document_size_bytes IS NULL
            AND document_sha256 IS NULL AND document_uploaded_by IS NULL AND document_uploaded_at IS NULL)
        OR
        (document_path IS NOT NULL AND document_mime_type IS NOT NULL AND document_size_bytes IS NOT NULL
            AND document_sha256 IS NOT NULL AND document_uploaded_by IS NOT NULL AND document_uploaded_at IS NOT NULL)
    );
