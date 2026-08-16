-- Hardening for feature/ui-fixes-and-route-estimate, Task 4: certificate
-- creation/confirmation is no longer something any logged-in user can do
-- to any company (see main.go's requireRole and company_certifications.go's
-- verifyCompanyCertification). Roles are intentionally coarse — three
-- tiers, no per-resource ownership — since this app has no per-company
-- user membership to scope anything finer to; see docs/COMPLIANCE_RISK.md
-- for the reasoning.
ALTER TABLE users
    ADD COLUMN role TEXT NOT NULL DEFAULT 'user'
        CHECK (role IN ('user', 'auditor_qa', 'admin'));

-- verified_by/verified_at are only ever set by verifyCompanyCertification,
-- never taken from client input on create/update — the same "stamped from
-- the session, not the request body" pattern recorded_by already uses.
-- compliance/engine.go now refuses to call a held record valid/
-- expiring_soon/expired unless BOTH a document is attached AND these two
-- are set — see CertRecord.HasDocument/VerifiedAt.
ALTER TABLE company_certifications
    ADD COLUMN verified_by INTEGER REFERENCES users(id),
    ADD COLUMN verified_at TIMESTAMPTZ;
