-- Carrier-role companies dedicated to lane legs (feature/carrier-compliance).
-- A carrier-role company already existed (Gamma Freight Carrier, seeded as
-- a *stop* in migrations/0009), but that's a different thing: a lane stop
-- represents a location the shipment physically sits at, while a leg's
-- carrier is who moves it *between* two stops — a separate dimension of
-- the same lane, not a role a single company fills twice. These two are
-- kept distinct in the demo data so the two concepts don't blur together.
--
-- Fictional names, as with every other negative-status demo record in this
-- project (see migrations/0009's comment) — no real carrier is attached to
-- an "unknown"/non-compliant record.
INSERT INTO companies (name, country, role) VALUES
    ('Zeta Air Cargo Partners', 'IE', 'carrier'),
    ('Theta Overland Freight', 'HU', 'carrier');
