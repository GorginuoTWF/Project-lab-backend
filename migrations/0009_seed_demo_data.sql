-- Demo dataset showing all four "no ambiguity" statuses at once, per a
-- four-company chain: manufacturer -> warehouse -> carrier -> distributor.
--   Alpha (stop 1): holds GDP, comfortably valid through the arrival date -> valid
--   Beta   (stop 2): holds GDP, but it expires BEFORE this stop's arrival -> expired
--   Gamma  (stop 3): no confirmation record on file at all             -> unknown
--   Delta  (stop 4): explicitly confirmed to NOT hold GDP              -> not_held
--
-- Demo login: compliance-demo@example.com / compliance-demo-2026
-- (a throwaway bcrypt hash generated for this seed only — not a real
-- credential, safe to keep in version control).

WITH demo_user AS (
    INSERT INTO users (name, email, password)
    VALUES ('Compliance Demo', 'compliance-demo@example.com', '$2a$10$516Zd6IR83x8Eg4FINPccOTl7RHw4iH0trrMiFLPreoDAiItSXj0m')
    RETURNING id
),
cert_type AS (
    INSERT INTO certification_types (code, name, issuing_body)
    VALUES ('GDP', 'Good Distribution Practice', 'EU')
    RETURNING id
),
company_alpha AS (
    INSERT INTO companies (name, country, role)
    VALUES ('Alpha Pharma Manufacturing', 'DE', 'manufacturer')
    RETURNING id
),
company_beta AS (
    INSERT INTO companies (name, country, role)
    VALUES ('Beta Cold Warehouse', 'NL', 'warehouse')
    RETURNING id
),
company_gamma AS (
    INSERT INTO companies (name, country, role)
    VALUES ('Gamma Freight Carrier', 'PL', 'carrier')
    RETURNING id
),
company_delta AS (
    INSERT INTO companies (name, country, role)
    VALUES ('Delta Regional Distributor', 'CZ', 'distributor')
    RETURNING id
),
cert_alpha AS (
    INSERT INTO company_certifications (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by)
    SELECT company_alpha.id, cert_type.id, 'held', '2025-01-01', '2027-06-01', 'GDP-ALPHA-001', 'uploaded certificate PDF', demo_user.id
    FROM company_alpha, cert_type, demo_user
),
cert_beta AS (
    -- Reads as fine "today" — the whole point of assessing against the
    -- arrival date instead of today is that this one has already lapsed
    -- by the time the shipment actually reaches this stop.
    INSERT INTO company_certifications (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by)
    SELECT company_beta.id, cert_type.id, 'held', '2024-01-01', '2026-09-05', 'GDP-BETA-001', 'uploaded certificate PDF', demo_user.id
    FROM company_beta, cert_type, demo_user
),
cert_delta AS (
    INSERT INTO company_certifications (company_id, certification_type_id, status, evidence_source, recorded_by)
    SELECT company_delta.id, cert_type.id, 'not_held', 'phone audit 2026-07-01: confirmed no GDP certification held', demo_user.id
    FROM company_delta, cert_type, demo_user
),
-- Gamma intentionally gets no company_certifications row at all -> unknown.
demo_product AS (
    INSERT INTO products (name)
    VALUES ('Cold-chain vaccine batch (demo)')
    RETURNING id
),
product_req AS (
    INSERT INTO product_requirements (product_id, certification_type_id)
    SELECT demo_product.id, cert_type.id FROM demo_product, cert_type
),
demo_lane AS (
    INSERT INTO lanes (owner_id, product_id, planned_departure_date)
    SELECT demo_user.id, demo_product.id, '2026-09-01'
    FROM demo_user, demo_product
    RETURNING id
)
INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival)
SELECT demo_lane.id, 1, company_alpha.id, '2026-09-03'::date FROM demo_lane, company_alpha
UNION ALL
SELECT demo_lane.id, 2, company_beta.id, '2026-09-10'::date FROM demo_lane, company_beta
UNION ALL
SELECT demo_lane.id, 3, company_gamma.id, '2026-09-15'::date FROM demo_lane, company_gamma
UNION ALL
SELECT demo_lane.id, 4, company_delta.id, '2026-09-20'::date FROM demo_lane, company_delta;
