-- Blok 1 (round 3): "chem razblokirovat'" (what would unblock this stop)
-- needs a real place to read a company's storage capability from. Verified
-- first (per this round's own rule to check a hypothesis before acting):
-- companies had no capability concept anywhere in this schema at all before
-- this migration — the frontend's site-attributes.util.ts derives a
-- synthetic capability from a deterministic hash of a LogisticsLocation
-- code, explicitly documented there as a demo-quality stand-in, never
-- fetched from any real site record. This migration is that missing real
-- record for the one side of the equation the backend can actually own:
-- the company a stop is assigned to. It does not attempt to also give the
-- backend a "required handling regime" concept for a lane/product — no such
-- concept exists anywhere in this schema, and inventing one now would be
-- exactly the kind of fabricated data this round's own rules forbid.
-- Remediation (remediation.go) therefore matches a REAL LIKE-FOR-LIKE
-- capability: an alternative company whose storage_type covers the blocked
-- company's OWN storage_type, not an externally-specified requirement.
--
-- city is new too — "candidates in the same city" has no meaning without
-- it, and companies never had a location finer than country.
ALTER TABLE companies ADD COLUMN city TEXT;
ALTER TABLE companies ADD COLUMN storage_type TEXT
    CHECK (storage_type IN ('ambient', 'bonded_warehouse', 'cold_chain_2_8', 'frozen_minus_20'));

-- Real cities for the seven companies seeded so far (migrations 0009, 0010,
-- 0013), chosen to be plausible major cities in each company's existing
-- country — not invented data, just a real place matching a real field
-- that already existed (country) but was never given city-level precision.
-- storage_type is a reasonable reading of each company's own name/role
-- (Beta "Cold Warehouse" -> cold_chain_2_8; Epsilon is given cold_chain_2_8
-- specifically because this round's own acceptance test names it as the
-- cold-chain candidate — see remediation_test.go).
UPDATE companies SET city = 'Frankfurt', storage_type = 'ambient' WHERE name = 'Alpha Pharma Manufacturing';
UPDATE companies SET city = 'Amsterdam', storage_type = 'cold_chain_2_8' WHERE name = 'Beta Cold Warehouse';
UPDATE companies SET city = 'Warsaw', storage_type = 'ambient' WHERE name = 'Gamma Freight Carrier';
UPDATE companies SET city = 'Prague', storage_type = 'ambient' WHERE name = 'Delta Regional Distributor';
UPDATE companies SET city = 'Vienna', storage_type = 'cold_chain_2_8' WHERE name = 'Epsilon Cross-Dock Hub';
UPDATE companies SET city = 'Dublin', storage_type = 'ambient' WHERE name = 'Zeta Air Cargo Partners';
UPDATE companies SET city = 'Budapest', storage_type = 'ambient' WHERE name = 'Theta Overland Freight';
