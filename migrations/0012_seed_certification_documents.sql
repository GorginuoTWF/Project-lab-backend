-- Attaches the four generated SAMPLE certificate/statement PDFs
-- (demo-evidence/, produced by tools/gencerts) to the four demo
-- company_certifications rows that have one. Gamma (unknown) deliberately
-- gets no row here — and no company_certifications row at all — so it
-- keeps demonstrating the fifth status: no record, nothing to check.
--
-- document_path is relative to EVIDENCE_ROOT (see certificate_documents.go),
-- not an absolute filesystem path, so it stays valid across environments.
-- Size and sha256 are hardcoded from the actual generated files (see the
-- output of `go run ./tools/gencerts`) rather than computed here, since
-- plain SQL has no way to hash a file on disk — the DB is only ever told
-- what the bytes already hash to, the same way an upload endpoint would.

UPDATE company_certifications SET
    document_path = 'demo-evidence/gdp-alpha-valid.pdf',
    document_mime_type = 'application/pdf',
    document_size_bytes = 4160,
    document_sha256 = '6ef0f00cadc40b70cf3d7d08c38ed0cf96ce3cb815c85747dd2dbf318cb5da5d',
    document_uploaded_by = (SELECT id FROM users WHERE email = 'compliance-demo@example.com'),
    document_uploaded_at = '2025-01-01T09:00:00Z'
WHERE reference_number = 'GDP-ALPHA-001';

UPDATE company_certifications SET
    document_path = 'demo-evidence/gdp-epsilon-expiring-soon.pdf',
    document_mime_type = 'application/pdf',
    document_size_bytes = 4185,
    document_sha256 = 'beb730d7e6cca86ce46d992d5d0bd102ffa40bd1d8dfda47f1badb37ab6b66cc',
    document_uploaded_by = (SELECT id FROM users WHERE email = 'compliance-demo@example.com'),
    document_uploaded_at = '2025-01-01T09:00:00Z'
WHERE reference_number = 'GDP-EPSILON-001';

UPDATE company_certifications SET
    document_path = 'demo-evidence/gdp-beta-expired.pdf',
    document_mime_type = 'application/pdf',
    document_size_bytes = 4198,
    document_sha256 = 'e16b724a8684181bdd11d45cf8d9e6c55fc60f84a5d47d87c009ddf2111b4e62',
    document_uploaded_by = (SELECT id FROM users WHERE email = 'compliance-demo@example.com'),
    document_uploaded_at = '2024-01-01T09:00:00Z'
WHERE reference_number = 'GDP-BETA-001';

-- Delta's row previously represented a bare "phone audit" claim with no
-- attached evidence (reference_number was blank). Now that a real sample
-- statement-of-non-compliance document exists for it, its reference_number
-- and evidence_source are updated to match what the document actually
-- says, instead of leaving the two out of sync.
UPDATE company_certifications SET
    reference_number = 'FAGG-NC-2026-0417',
    evidence_source = 'FAGG/AFMPS statement of non-compliance following on-site inspection (public registry: EudraGMDP)',
    document_path = 'demo-evidence/gdp-delta-statement-of-non-compliance.pdf',
    document_mime_type = 'application/pdf',
    document_size_bytes = 4395,
    document_sha256 = '0c68e2c9556db107df1075ab6b35ea94dd3acd2d0d2322f4c4f90463c07509d8',
    document_uploaded_by = (SELECT id FROM users WHERE email = 'compliance-demo@example.com'),
    document_uploaded_at = '2026-07-01T09:00:00Z'
WHERE company_id = (SELECT id FROM companies WHERE name = 'Delta Regional Distributor')
  AND status = 'not_held';
