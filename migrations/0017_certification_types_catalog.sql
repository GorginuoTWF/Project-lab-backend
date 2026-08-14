-- New certification kinds needed by the product catalog (migration 0018).
-- GDP and CEIV already exist (migrations 0009, 0016).
--
-- One deliberate simplification, worth stating: the task's own reference
-- table lists "ADR либо IATA DGR" (ADR *or* IATA DGR) for dangerous goods —
-- an either-of-two-satisfies relationship. product_requirements has no
-- concept of alternative/either-or requirements (it's a flat AND across
-- rows), and modeling that properly would mean a real requirement-group
-- schema change well beyond "add a product catalog". ADR_DGR below
-- represents the combined real-world authorization instead of splitting
-- into two alternative certification_types — the code and name say so
-- explicitly so this isn't mistaken for an oversight.
INSERT INTO certification_types (code, name, issuing_body) VALUES
    ('GMP', 'Good Manufacturing Practice', 'EU'),
    ('WDA', 'Wholesale Distribution Authorisation', 'EU'),
    ('CS_LICENSE', 'Controlled Substances License', 'National Competent Authority'),
    ('BLOOD_HANDLING', 'Blood and Blood Products Handling Authorisation', 'EU'),
    ('ADR7', 'ADR Class 7 — Radioactive Materials Transport', 'UNECE'),
    ('ISO13485', 'ISO 13485 — Medical Devices Quality Management', 'ISO'),
    ('ADR_DGR', 'Dangerous Goods Transport Authorisation (ADR / IATA DGR)', 'UNECE / IATA');
