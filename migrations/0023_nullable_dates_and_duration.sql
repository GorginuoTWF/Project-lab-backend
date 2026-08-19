-- Blok 1 (feature/risk-explainability round 2): the UI is removing every
-- date-input field for a route (departure date, per-stop expected arrival).
-- The compliance engine now computes an assessment anchor date itself
-- (server "now" at evaluation time) plus each stop's ETA from cumulative
-- lane_legs.expected_duration_hours, instead of reading these columns. Per
-- the task's own rule ("don't drop date fields, make them nullable and stop
-- sending them"), the columns stay — they just stop being required inputs
-- and stop being read by the assessment path (risk_assessment.go).
--
-- expected_duration_hours also becomes nullable: it was NOT NULL DEFAULT 0,
-- which made "not set" indistinguishable from "explicitly zero hours" —
-- exactly the silent-zero the task explicitly forbids substituting.
ALTER TABLE lanes ALTER COLUMN planned_departure_date DROP NOT NULL;
ALTER TABLE lane_legs ALTER COLUMN expected_duration_hours DROP NOT NULL;
ALTER TABLE lane_legs ALTER COLUMN expected_duration_hours DROP DEFAULT;
