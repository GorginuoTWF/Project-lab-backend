-- A meaningful product catalog: pick a cargo, see exactly which
-- certifications its chain is required to hold, and where (stop vs leg).
-- Ten products carry real requirements; three carry none at all — the
-- "certificates not required" outcome (Stage 3 of PRODUCT_CATALOG_PROMPT.md)
-- needs a genuine example to be checkable, not just a code path.
--
-- applies_to spread deliberately: storage/handling requirements (GDP, GMP,
-- WDA, CS_LICENSE, BLOOD_HANDLING, ISO13485) are 'stop'; transport-specific
-- ones (ADR7, ADR_DGR, CEIV) are 'leg'; the vaccine cold-chain product uses
-- 'both' for GDP since cold-chain integrity genuinely spans storage and
-- transport alike, not just one or the other.

INSERT INTO products (name) VALUES
    ('Vaccine Shipment (2-8C Cold Chain)'),
    ('Frozen Biologics (-20C)'),
    ('mRNA Ultra-Cold Product (-70C)'),
    ('Controlled Substance (Opioid Analgesic)'),
    ('Clinical Trial Investigational Product'),
    ('Blood Plasma Products'),
    ('Radiopharmaceutical'),
    ('Sterile Medical Devices'),
    ('Dangerous Goods (Lithium Batteries)'),
    ('Pharma Air Freight (CEIV Lane)'),
    ('Retail Packaging Cartons'),
    ('Printed Materials and Labels'),
    ('Empty Transport Container (Backhaul)');

-- Vaccine Shipment: GDP matters at every touchpoint, storage and transport.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'both', ''
FROM products p, certification_types ct
WHERE p.name = 'Vaccine Shipment (2-8C Cold Chain)' AND ct.code = 'GDP';

-- Frozen Biologics: storage/handling only.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Frozen Biologics (-20C)' AND ct.code = 'GDP';

-- mRNA Ultra-Cold: same, storage/handling only.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'mRNA Ultra-Cold Product (-70C)' AND ct.code = 'GDP';

-- Controlled Substance: three stop-scoped requirements stacked on one product.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Controlled Substance (Opioid Analgesic)' AND ct.code IN ('GDP', 'WDA', 'CS_LICENSE');

-- Clinical Trial Investigational Product: manufacturing and distribution both checked.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Clinical Trial Investigational Product' AND ct.code IN ('GMP', 'GDP');

-- Blood Plasma Products.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Blood Plasma Products' AND ct.code IN ('GDP', 'BLOOD_HANDLING');

-- Radiopharmaceutical: GDP at stops, ADR class 7 specifically for the legs
-- that actually move it.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Radiopharmaceutical' AND ct.code = 'GDP';
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'leg', ''
FROM products p, certification_types ct
WHERE p.name = 'Radiopharmaceutical' AND ct.code = 'ADR7';

-- Sterile Medical Devices: quality management at the handling stops.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'stop', ''
FROM products p, certification_types ct
WHERE p.name = 'Sterile Medical Devices' AND ct.code = 'ISO13485';

-- Dangerous Goods (Lithium Batteries): purely a transport authorization,
-- not tied to a specific mode.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'leg', ''
FROM products p, certification_types ct
WHERE p.name = 'Dangerous Goods (Lithium Batteries)' AND ct.code = 'ADR_DGR';

-- Pharma Air Freight: the canonical leg-scoped, mode-restricted example —
-- IATA CEIV Pharma only matters for the legs actually flown.
INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode)
SELECT p.id, ct.id, 'leg', 'Air Hub'
FROM products p, certification_types ct
WHERE p.name = 'Pharma Air Freight (CEIV Lane)' AND ct.code = 'CEIV';

-- Retail Packaging Cartons, Printed Materials and Labels, Empty Transport
-- Container: deliberately no product_requirements rows at all — these are
-- the "certificates not required" catalog entries (Stage 3).
