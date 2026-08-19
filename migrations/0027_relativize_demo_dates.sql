-- Round 4 audit, Блок 1 п.7: the five-status demo lane (migrations 0009,
-- 0010, 0016) used fixed calendar expiry dates picked to read correctly as
-- of round-3 authoring time. But every stop/leg's assessed date is ALWAYS
-- "now() + cumulative leg duration hours" (compliance/engine.go's
-- AssessLaneWithLegs/computeStopETAs) -- never a stored date -- so that
-- assessed date keeps advancing one real day per real day, while a fixed
-- expires_at does not. The gap between them shrinks by exactly one day per
-- day that passes, so the demo silently ratchets through
-- valid -> expiring_soon -> expired over real time no matter what anyone
-- does in the app. Confirmed already happening as of this audit: Beta
-- (intended: expired) had already drifted to expiring_soon.
--
-- Fix: re-anchor every demo cert's issued_at/expires_at to now() AT THE
-- MOMENT THIS MIGRATION RUNS, chosen relative to each stop/leg's own fixed
-- ETA offset (Alpha=+0d, Beta via leg1=+7d [168h], Epsilon via legs
-- 1-4=+22d [168+120+120+120h] -- see migrations/0016) so each keeps
-- reading as its intended status for as long as possible:
--
--   Alpha (GDP-ALPHA-001), Zeta (CEIV-ZETA-001) -- valid:
--     expires_at = now() + 3 years. Will eventually decay too, but on a
--     timescale far past this prototype's realistic review window.
--
--   Beta (GDP-BETA-001) -- expired:
--     expires_at = now() - 30 days. Permanently in the past relative to
--     any future (>= now) ETA -- this status can never drift again, unlike
--     the original design, which was only "expired" for a narrow band of
--     real dates.
--
--   Epsilon (GDP-EPSILON-001) -- expiring_soon:
--     expires_at = now() + 52 days (22-day ETA + the engine's real 30-day
--     defaultExpiringSoonWindowDays -- risk_assessment.go:15; migration
--     0010's own comment says "7 days", which was true when it was
--     written but is stale today, fixed alongside this migration). This
--     is the ONE status that cannot be made permanently stable by a
--     static seed: expiring_soon is inherently the narrow transition band
--     between valid and expired, and the gap between a fixed expires_at
--     and the always-advancing assessed date shrinks by one day per real
--     day no matter what value is chosen here. It reads correctly as of
--     this migration's own run date and will itself decay to 'expired'
--     roughly 30 days after that -- a real, correctly-computed compliance
--     outcome, just not the originally-intended demo label. Keeping this
--     one status pinned indefinitely would need a scheduled reseed job,
--     which is new functionality out of scope this round -- see
--     docs/PROJECT_AUDIT.md.
--
-- Gamma (unknown, no cert row) and Delta (not_held, no expires_at) have no
-- date dependency at all and were never at risk.

UPDATE company_certifications
   SET issued_at = now() - interval '2 years', expires_at = now() + interval '3 years'
 WHERE reference_number = 'GDP-ALPHA-001';

UPDATE company_certifications
   SET issued_at = now() - interval '2 years', expires_at = now() - interval '30 days'
 WHERE reference_number = 'GDP-BETA-001';

UPDATE company_certifications
   SET issued_at = now() - interval '2 years', expires_at = now() + interval '52 days'
 WHERE reference_number = 'GDP-EPSILON-001';

UPDATE company_certifications
   SET issued_at = now() - interval '2 years', expires_at = now() + interval '3 years'
 WHERE reference_number = 'CEIV-ZETA-001';
