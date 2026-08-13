-- Confirmation records, not a flag. A row's existence and its `status` are
-- both meaningful:
--   - no row at all for (company, certification_type)  -> "unknown" to the caller
--   - a row with status='held'                          -> an actual certificate;
--     expires_at may still be NULL, which the compliance engine treats as
--     "unknown" too (a claim of holding it with no verifiable expiry is not
--     enough to call it valid)
--   - a row with status='not_held'                       -> someone explicitly
--     checked and confirmed the company does NOT hold this certification.
--     This is a real, positive assertion — deliberately not the same
--     information state as "no row exists".
CREATE TABLE company_certifications (
    id SERIAL PRIMARY KEY,
    company_id INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    certification_type_id INTEGER NOT NULL REFERENCES certification_types(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'held' CHECK (status IN ('held', 'not_held')),
    issued_at DATE,
    expires_at DATE,
    reference_number TEXT NOT NULL DEFAULT '',
    evidence_source TEXT NOT NULL DEFAULT '',
    recorded_by INTEGER REFERENCES users(id),
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_company_certifications_lookup
    ON company_certifications (company_id, certification_type_id);
