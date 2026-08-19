-- Blok 2 (round 3): two facts a lane_assessments row (Etap 2) never
-- recorded. rules_version lets two old snapshots be told apart when the
-- scoring rules themselves changed between them (see lane_assessments.go's
-- RulesVersion constant). coverage is the fraction of cells that resolved
-- to something other than 'unknown' at snapshot time — a real, computed
-- number from the same Summary the snapshot already freezes, not invented.
-- No numeric "score" column: nothing on the backend computes a 0-100 score
-- for a lane (that's a frontend-only RiskVerdict concept, built from data
-- — operational site-capability flags — this backend never sees) — see
-- docs/COMPLIANCE_RISK.md's own note on why that column is deliberately
-- absent even though it appears in this round's own prompt.
ALTER TABLE lane_assessments ADD COLUMN rules_version TEXT NOT NULL DEFAULT 'unversioned';
ALTER TABLE lane_assessments ADD COLUMN coverage REAL NOT NULL DEFAULT 1.0;
ALTER TABLE lane_assessments ALTER COLUMN rules_version DROP DEFAULT;
ALTER TABLE lane_assessments ALTER COLUMN coverage DROP DEFAULT;
