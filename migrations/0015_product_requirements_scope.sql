-- A product's certification requirements used to be a single flat list,
-- applied uniformly to every stop on the lane. That was never true in
-- practice: a warehouse needs GDP, an air carrier moving the same pharma
-- needs its own certification on top. applies_to distinguishes which
-- entity a requirement is checked against; transport_mode further narrows
-- a leg-scoped requirement to only the legs that actually use that mode
-- (e.g. an air-cargo-specific certification has no bearing on a ground
-- leg). transport_mode = '' (the default) means "every leg, regardless of
-- mode" — not "no legs".
--
-- Existing rows default to 'stop' with no transport_mode restriction —
-- exactly their current behavior, unchanged by this migration.
ALTER TABLE product_requirements
    ADD COLUMN applies_to TEXT NOT NULL DEFAULT 'stop' CHECK (applies_to IN ('stop', 'leg', 'both')),
    ADD COLUMN transport_mode TEXT NOT NULL DEFAULT '';
