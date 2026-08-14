-- Adds the leg dimension to the existing five-stop demo lane (see
-- migrations/0009, 0010): the carriers moving cargo *between* Alpha,
-- Beta, Gamma, Delta and Epsilon, plus a leg-scoped, air-only
-- certification requirement to demonstrate product_requirements.applies_to
-- (migrations/0015) actually restricting which legs get checked.
--
-- Carrier coverage mirrors the stop-level demo's five-status spread, just
-- with fewer cases (legs don't need all five to prove the mechanism):
--   leg 1 (Alpha->Beta):   Zeta Air Cargo Partners, Air Hub, holds CEIV  -> valid
--   leg 2 (Beta->Gamma):   Theta Overland Freight, Ground/Reefer          -> CEIV doesn't apply (mode mismatch)
--   leg 3 (Gamma->Delta):  Theta Overland Freight, Air Hub, no CEIV record -> unknown
--   leg 4 (Delta->Epsilon): no carrier assigned, Air Hub                 -> unknown (no carrier)
--
-- expected_arrival per leg matches the destination-side stop's own
-- expected_arrival already seeded in 0009/0010 — the leg's duration is
-- therefore exactly the gap between consecutive stops' arrival dates
-- (168h / 120h / 120h / 120h), so a from-scratch frontend build of this
-- same lane (Stage 5 of CARRIER_COMPLIANCE_PROMPT.md: dates computed from
-- cumulative leg durations) reproduces these exact dates.

WITH demo_user AS (
    SELECT id FROM users WHERE email = 'compliance-demo@example.com'
),
demo_lane AS (
    SELECT lanes.id
    FROM lanes
    JOIN demo_user ON demo_user.id = lanes.owner_id
    JOIN products ON products.id = lanes.product_id
    WHERE lanes.planned_departure_date = '2026-09-01'
      AND products.name = 'Cold-chain vaccine batch (demo)'
),
ceiv_type AS (
    INSERT INTO certification_types (code, name, issuing_body)
    VALUES ('CEIV', 'IATA CEIV Pharma', 'IATA')
    RETURNING id
),
demo_product AS (
    SELECT id FROM products WHERE name = 'Cold-chain vaccine batch (demo)'
),
ceiv_requirement AS (
    INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
    SELECT demo_product.id, ceiv_type.id, 'leg', 'Air Hub'
    FROM demo_product, ceiv_type
),
company_zeta AS (
    SELECT id FROM companies WHERE name = 'Zeta Air Cargo Partners'
),
company_theta AS (
    SELECT id FROM companies WHERE name = 'Theta Overland Freight'
),
cert_zeta AS (
    INSERT INTO company_certifications (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by)
    SELECT company_zeta.id, ceiv_type.id, 'held', '2025-01-01', '2028-01-01', 'CEIV-ZETA-001', 'uploaded certificate PDF', demo_user.id
    FROM company_zeta, ceiv_type, demo_user
)
-- Theta intentionally gets no company_certifications row for CEIV at all
-- -> unknown wherever it carries an Air Hub leg.
INSERT INTO lane_legs (lane_id, sequence, from_stop_sequence, to_stop_sequence, carrier_company_id, transport_mode, expected_duration_hours, expected_arrival)
SELECT demo_lane.id, 1, 1, 2, company_zeta.id, 'Air Hub', 168, '2026-09-10'::date
FROM demo_lane, company_zeta
UNION ALL
SELECT demo_lane.id, 2, 2, 3, company_theta.id, 'Ground/Reefer', 120, '2026-09-15'::date
FROM demo_lane, company_theta
UNION ALL
SELECT demo_lane.id, 3, 3, 4, company_theta.id, 'Air Hub', 120, '2026-09-20'::date
FROM demo_lane, company_theta
UNION ALL
SELECT demo_lane.id, 4, 4, 5, NULL, 'Air Hub', 120, '2026-09-25'::date
FROM demo_lane;
