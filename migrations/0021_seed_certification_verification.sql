-- Without this, migration 0020's new document+verification gate would
-- collapse three of the demo dataset's five carefully-constructed statuses
-- (Alpha/Epsilon/Beta, all 'held' with a document from migration 0012) down
-- to 'unknown', since none of them had an auditor sign-off yet. This
-- promotes the single demo account to 'admin' (this app has no separate
-- registration flow for auditors, and one omnipotent demo account matches
-- how the rest of the seed data already treats it) and has it verify
-- exactly the three records that need it to keep demonstrating
-- valid/expiring_soon/expired live in the demo report.
--
-- Gamma (no record at all -> unknown) and Delta (not_held, an explicit
-- absence attestation that was never a document+verification claim in the
-- first place) are deliberately left untouched.
--
-- To see the NEW "claimed but unverified" state this migration doesn't
-- produce, register a fresh account (role defaults to 'user') and inspect
-- any 'held' record it creates — see the manual verification checklist.

UPDATE users SET role = 'admin' WHERE email = 'compliance-demo@example.com';

UPDATE company_certifications SET
    verified_by = (SELECT id FROM users WHERE email = 'compliance-demo@example.com'),
    verified_at = '2025-01-02T09:00:00Z'
WHERE reference_number IN ('GDP-ALPHA-001', 'GDP-EPSILON-001', 'GDP-BETA-001');
