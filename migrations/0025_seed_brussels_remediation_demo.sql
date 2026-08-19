-- Blok 1 (round 3): a real, seeded "blocked stop in Brussels with an
-- available replacement" scenario, so the remediation feature has
-- something genuine to demo end to end in the running app (used by the
-- Playwright scenario in Blok 4) rather than only existing in an isolated
-- Go unit test. Reuses the existing GDP certification type (migration
-- 0009) rather than inventing a new one.
WITH gdp AS (
    SELECT id FROM certification_types WHERE code = 'GDP'
),
demo_user AS (
    SELECT id FROM users WHERE email = 'compliance-demo@example.com'
),
-- Blocked: holds no GDP record at all (not_held-in-spirit via an explicit
-- 'not_held' row, same pattern as Delta in migration 0009) — this is the
-- stop remediation.go's TestFindRemediationCandidates_LiveDatabase and the
-- e2e scenario both exercise.
blocked_co AS (
    INSERT INTO companies (name, country, city, role, storage_type)
    VALUES ('Brussels Bonded Storage Ltd', 'BE', 'Brussels', 'warehouse', 'bonded_warehouse')
    RETURNING id
),
-- A real, valid replacement: same city, cold-chain capable, holds GDP with
-- a document attached (ranks above a documentless or expiring_soon
-- candidate per Blok 1 item 3's ranking rule).
candidate_co AS (
    INSERT INTO companies (name, country, city, role, storage_type)
    VALUES ('Brussels Cold Chain Partners', 'BE', 'Brussels', 'warehouse', 'cold_chain_2_8')
    RETURNING id
),
blocked_cert AS (
    INSERT INTO company_certifications (company_id, certification_type_id, status, evidence_source, recorded_by)
    SELECT blocked_co.id, gdp.id, 'not_held', 'phone audit 2026-08-01: confirmed no GDP certification held', demo_user.id
    FROM blocked_co, gdp, demo_user
),
-- held + document + verified is what the engine actually requires to call
-- a record "valid" (compliance/engine.go's AssessRecordStatus) — held
-- alone would read as "unknown" (claimed but unverified), which would
-- make this row useless as a remediation candidate. document_path/sha256
-- come from a real generated PDF (tools/gencerts), same convention as
-- migration 0012's four; verified_by/at stamped the same way migration
-- 0021's does.
candidate_cert AS (
    INSERT INTO company_certifications (
        company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by,
        document_path, document_mime_type, document_size_bytes, document_sha256, document_uploaded_by, document_uploaded_at,
        verified_by, verified_at
    )
    SELECT candidate_co.id, gdp.id, 'held', '2025-06-01', '2028-06-01', 'GDP-BRU-COLD-001', 'uploaded certificate PDF', demo_user.id,
        'demo-evidence/gdp-brussels-cold-chain-partners-valid.pdf', 'application/pdf', 4175,
        '97bd7c8f84a20fd91f2fd42d0c0ce96ed7283533e9224c32c0d09ae678368370', demo_user.id, '2025-06-01T09:00:00Z',
        demo_user.id, '2025-06-02T09:00:00Z'
    FROM candidate_co, gdp, demo_user
)
SELECT 1;
