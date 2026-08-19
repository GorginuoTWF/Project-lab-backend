-- Adds the fifth status the demo dataset was missing: a company whose
-- certificate is still valid on the stop's arrival date, but lapses
-- within the warning window after it -> expiring_soon. The window was 7
-- days when this comment was first written; the engine's real constant
-- (defaultExpiringSoonWindowDays, risk_assessment.go) is 30 days as of the
-- round 4 audit that corrected this comment -- check that constant, not
-- this file, for the current value. This is the most debatable rule in the
-- engine (see compliance/engine.go's doc comment on the resolved
-- expiring_soon/expired boundary ambiguity), so it's worth being able to
-- see it live in the demo data, not just in the unit tests. (The literal
-- expires_at below is also superseded — see migrations/0027 for why a
-- fixed calendar date here decays over real time, and where the live
-- value actually comes from.)
--
-- Appends to the same lane 0009 created (owned by the demo user, for the
-- same product) as stop 5, rather than creating a whole new lane, so the
-- demo report shows all five statuses in one place.

WITH demo_user AS (
    SELECT id FROM users WHERE email = 'compliance-demo@example.com'
),
cert_type AS (
    SELECT id FROM certification_types WHERE code = 'GDP'
),
demo_lane AS (
    SELECT lanes.id
    FROM lanes
    JOIN demo_user ON demo_user.id = lanes.owner_id
    JOIN products ON products.id = lanes.product_id
    WHERE lanes.planned_departure_date = '2026-09-01'
      AND products.name = 'Cold-chain vaccine batch (demo)'
),
company_epsilon AS (
    INSERT INTO companies (name, country, role)
    VALUES ('Epsilon Cross-Dock Hub', 'AT', 'warehouse')
    RETURNING id
),
cert_epsilon AS (
    -- Valid on the 2026-09-25 arrival date, but expires exactly 7 days
    -- after it.
    INSERT INTO company_certifications (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by)
    SELECT company_epsilon.id, cert_type.id, 'held', '2025-01-01', '2026-10-02', 'GDP-EPSILON-001', 'uploaded certificate PDF', demo_user.id
    FROM company_epsilon, cert_type, demo_user
)
INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival)
SELECT demo_lane.id, 5, company_epsilon.id, '2026-09-25'::date
FROM demo_lane, company_epsilon;
