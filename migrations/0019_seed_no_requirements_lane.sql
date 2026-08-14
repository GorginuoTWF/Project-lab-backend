-- A second demo lane for compliance-demo@example.com, sitting right next
-- to the original five-status one (migrations 0009/0010/0016): this one
-- carries "Retail Packaging Cartons" — a product with zero
-- product_requirements rows — so the "certificates not required" outcome
-- (Stage 3 of PRODUCT_CATALOG_PROMPT.md) has a real, browsable example in
-- the demo data, not just a code path exercised by tests.
--
-- Reuses two of the existing demo companies (Alpha, Beta) rather than
-- inventing new ones — this lane's whole point is that its product needs
-- no certifications from either of them, so which companies they are
-- barely matters.

WITH demo_user AS (
    SELECT id FROM users WHERE email = 'compliance-demo@example.com'
),
cartons_product AS (
    SELECT id FROM products WHERE name = 'Retail Packaging Cartons'
),
company_alpha AS (
    SELECT id FROM companies WHERE name = 'Alpha Pharma Manufacturing'
),
company_beta AS (
    SELECT id FROM companies WHERE name = 'Beta Cold Warehouse'
),
no_req_lane AS (
    INSERT INTO lanes (owner_id, product_id, planned_departure_date)
    SELECT demo_user.id, cartons_product.id, '2026-08-10'
    FROM demo_user, cartons_product
    RETURNING id
)
INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival)
SELECT no_req_lane.id, 1, company_alpha.id, '2026-08-11'::date FROM no_req_lane, company_alpha
UNION ALL
SELECT no_req_lane.id, 2, company_beta.id, '2026-08-14'::date FROM no_req_lane, company_beta;
