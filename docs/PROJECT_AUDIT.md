# Round 4 audit — Блок 1

Full-project audit across both repos (`Project-lab-backend`, `Project-lab-frontend`), per the
round 4 prompt's own rule: **no new functionality this round** — only fixing errors, merging the
certificate pages (Блок 2, separate document/commit), and preparing for publication (Блок 3-5).
Findings below are grouped by the prompt's own three categories. "Fixed" means applied directly
during this audit (safe, no blast radius beyond the fix itself); "Documented" means left
untouched because fixing it has real blast radius or is out of this round's scope — those are
recommendations, not completed work. Anything not directly confirmed against running code or a
passing test is labeled a hypothesis, not stated as fact.

Provenance: findings came from three sources — my own direct reading/testing, a background
audit agent scoped to `Project-lab-backend/docs/` vs code, and a second background audit agent
scoped to `Project-lab-frontend/docs/` vs code (dead-code + doc-staleness sweep). All three are
folded in below without distinguishing which found what, since every finding was independently
re-verified against the actual code before being written up here.

## Ошибки (things that work wrong)

### 1. [FIXED] Demo compliance lane's five-status spread decayed over real calendar time

**What was wrong:** The five-company demo lane (`migrations/0009`, `0010`, `0016` — Alpha
[valid] / Beta [expired] / Gamma [unknown] / Delta [not_held] / Epsilon [expiring_soon]) was
seeded with fixed calendar dates (`expires_at`, stop/leg `expected_arrival`). But
`compliance/engine.go`'s `AssessLaneWithLegs` always assesses against `time.Now()` plus each
stop's cumulative leg duration — never a stored arrival date (confirmed: `risk_assessment.go`'s
`loadLaneStopsForAssessment` no longer even selects `expected_arrival`). Since that assessed
date always equals *today* + a fixed hour offset, it advances one real day per real day, while
a stored `expires_at` does not — the gap between them shrinks by exactly one day per day that
passes. Confirmed already broken as of this audit (2026-08-19): Beta had drifted from its
intended `expired` to `expiring_soon`, which also moved `worst_stop_sequence` off of stop 2
onto Delta.

**Fix:** `migrations/0027_relativize_demo_dates.sql` — a new migration that re-anchors every
demo cert's `issued_at`/`expires_at` to `now()` at the moment it runs, calibrated against each
stop's fixed ETA-from-origin offset (Alpha +0d, Beta +7d, Epsilon +22d, from the leg-hour
durations in migration 0016):
- Alpha, Zeta (`valid`): `expires_at = now() + 3 years` — stable for a very long time.
- Beta (`expired`): `expires_at = now() - 30 days` — permanently in the past relative to any
  future (≥ now) assessed date. This is **more** stable than the original design, not just a
  reset: an expiry fixed in the past can never drift back to valid.
- Epsilon (`expiring_soon`): `expires_at = now() + 52 days` (22-day ETA + the engine's real
  30-day `defaultExpiringSoonWindowDays`).
- Gamma (no cert row) and Delta (`not_held`, no `expires_at`) have no date dependency and were
  never at risk.

Verified live after applying: `GET /api/lanes/{id}/risk-assessment` now returns
`valid / expired / unknown / not_held / expiring_soon` for stops 1-5 respectively, and
`worst_stop_sequence: 2` again.

**Known, accepted limitation — not fixed, not fixable within this round's rules:**
`expiring_soon` is inherently the narrow transition band between `valid` and `expired`. Because
the assessed date always advances with real time while a stored `expires_at` doesn't, the gap
between them shrinks by one day per real day *no matter what value is chosen* — so Epsilon will
itself decay from `expiring_soon` to `expired` roughly 30 days after migration 0027 is applied.
That's a correct compliance outcome, not a bug, and permanently pinning it would need a
scheduled reseed job — new functionality, explicitly out of scope this round. Left as a
documented, expected limitation (see `docs/COMPLIANCE_RISK.md`'s demo-lane section).

### 2. [FIXED] Migration 0010's inline comment claimed a 7-day expiring-soon window

`migrations/0010_seed_expiring_soon_company.sql`'s own comment said "warning window (7 days)".
The engine's real constant (`defaultExpiringSoonWindowDays`, `risk_assessment.go:15`) is 30
days — the window was widened at some point after this comment was written and the comment was
never updated. Fixed the comment to point at the real constant instead of repeating a number
that can go stale again.

## Неточности (works, but contradicts another part of the project)

### 3. [FIXED] `migrations/0024`'s own comment contradicted what `remediation.go` actually does

The migration's comment claimed remediation matched candidates against "the blocked company's
OWN storage_type" as a real like-for-like capability check. `remediation.go`'s actual behavior
(confirmed by reading it and `docs/COMPLIANCE_RISK.md`'s "what storage_type is deliberately NOT
used for" section) is that `storage_type` is returned as informational context only — never
filtered or ranked on. This was an earlier draft's comment that never got updated to match what
shipped. Fixed.

### 4. [FIXED] `docs/COMPLIANCE_RISK.md` — per-cell field list stated as exhaustive, wasn't

The doc enumerated 6 fields on a compliance cell as if that were the complete list; the real
list has grown since. Fixed to point at `riskAssessmentCell`/`riskAssessmentLegCell` in
`risk_assessment.go` as the actual source of truth instead of a copy that will go stale again.
Also added the missing cross-reference that `POST /api/lanes/{id}/assessments` computes the
identical thing as the GET endpoint and additionally freezes it into `lane_assessments`.

### 5. [FIXED] `docs/COMPLIANCE_RISK.md` — demo lane's "worst_stop_sequence" claim was stale

Directly related to finding #1 above — the doc asserted the demo lane's worst stop was verified
"end to end" as stop 2, without noting this depended on when it was checked. Rewritten to
explain the actual mechanism, why it drifted, and how migration 0027 fixes it (see #1).

### 6. [FIXED] `docs/NEXT_STEPS.md` — stale `main.go` line count and package-split claim

Claimed `main.go` was "~950 lines" and implied everything still lived in one file. Actual: 1117
lines, and most new entities have already been split into separate files (`companies.go`,
`lane_assessments.go`, `remediation.go`, `expiring.go`, `assessment_diff.go`, etc.) — the
document's own recommendation ("split it") was followed in practice, just never reflected in
the text. Fixed to state the real number and point at the real file listing instead of a count
that drifts every time a file is added.

### 7. [FIXED] `frozen` vs `frozen_minus_20` — same concept, different spelling across repos

Backend: `companies.storage_type` (`migrations/0024`) has a real CHECK constraint using
`frozen_minus_20`. Frontend: `site-attributes.util.ts`'s synthetic `STORAGE_TYPES` demo
vocabulary used `frozen` for the same concept — confirmed via `CAPABILITY_MATRIX`'s own value
array, which already correctly referenced `frozen_minus_20` while only the *key* didn't. Renamed
the frontend's `STORAGE_TYPES` entry, `STORAGE_TYPE_LABEL` key, and `CAPABILITY_MATRIX` key to
`frozen_minus_20`, plus the 4 matching test usages in `site-attributes.util.spec.ts`. Verified:
`ng build` and `ng test` (144/144 passing) both clean afterward, and a repo-wide grep confirms
no remaining bare `'frozen'` reference.

Also fixed, while in the same file: the module's header comment claimed neither `companies` nor
`products` has any real column for this concept — true for `products`, but stale for
`companies` since migration 0024 added a real `storage_type` column (round 3). Corrected to
note the module's vocabulary was never reconciled with that column until this round, and that
even reconciled, the module still derives its value from a hash rather than a real lookup.

### 8. [FIXED] `docs/RISK_MODEL.md` — `company_not_linked` claimed unwired, but is wired

The doc's "Known gaps" section claimed neither `unverified_site` nor `company_not_linked` were
threaded through as a `NotEvaluatedItem`. `company_not_linked` actually is:
`complianceNotEvaluated` (`risk-explanation.service.ts:144-152`) returns
`{ notEvaluated: [{ scope: 'stop', refId, reason: 'company_not_linked' }], coverage: 0 }` when
`!compliance.companyLinked`, called directly from `buildStopComplianceVerdict`, and covered by
`risk-explanation.service.spec.ts`. `unverified_site` genuinely is still unwired (no
`NotEvaluatedReason` for it exists in `models.ts`) — that half of the claim stands. Fixed the
doc to state the split accurately instead of lumping both together as equally unstarted.

### 9. [FIXED] `docs/RISK_MODEL.md` — claimed only `lane-overview` calls `risk-explanation`

`lane-editor.component.ts` also imports `RiskExplanationComponent` and calls
`buildStopOperationalVerdict` (confirmed: `lane-editor.component.html` renders
`<app-risk-explanation>`). `analysis`/`compliance-report` genuinely still don't call it
(reconfirmed by grep, zero matches) — that part of the doc was accurate. Fixed the "only
lane-overview" framing.

### 10. [FIXED] `.status-chip--no_requirements` had no explicit CSS rule (frontend)

`compliance-report.component.html`'s snapshot-history row binds
`[class]="'status-chip--' + entry.overall_status"`, and `overall_status` can be
`'no_requirements'` (`overallStatusFromSummary`, `lane_assessments.go`). `styles.css` had no
`.status-chip--no_requirements` rule, so it rendered correctly (green) only by falling through
to the base `.status-chip` class's own default color — which happened to coincidentally match a
*deliberate* convention used elsewhere in the same template (a hardcoded
`status-chip--valid` for the same semantic case in the live view). Added the missing explicit
rule so the correct rendering is no longer an accident of CSS fallthrough.

### 11. [DOCUMENTED, not fixed] Duplicate live implementation of "what's expiring"

Three separate, independently-live pieces of UI currently show overlapping "what's expiring"
data: `lane-overview.component.ts`'s inline widget (`listExpiringCertifications`, a flat-array
wrapper kept specifically "so existing callers don't need to change"), the dedicated
`/expiring` page (`expiring.component.ts`), and the sidebar badge
(`shell.component.ts`/`shell.component.html`). This is not dead code — all three render live and
no doc claims otherwise — but it's a real duplicate implementation of the same feature.
**Directly relevant to Блок 2** (merging the certificate pages): worth deciding there whether
`lane-overview`'s inline widget should also point at the merged page instead of duplicating its
own version, though that widget itself is out of this round's explicit merge target (only the
directory page + `/expiring` page were named for merging).

### 12. [DOCUMENTED, not fixed] `docs/DEV_SETUP.md` describes a `.claude/settings.json` that doesn't exist

The doc describes a committed, project-level `.claude/settings.json` in both repos with a
`git push` deny rule, `.env` read-deny, and `evidence-storage/**` read-deny — and states this
enforcement is *why* Блок 5 of this very round's own prompt can say "lift the `Bash(git push *)`
deny rule in `.claude/settings.json`". That file does not exist in either repo today. Only
`Project-lab-backend/.claude/settings.local.json` exists (gitignored, per-machine, no deny rules
at all — just a small `allow` list for `gofmt`/`go build`/`go test`/`go vet`). Frontend has no
`.claude/settings*.json` at all. **Action needed in Блок 3**: create the real
`.claude/settings.json` in both repos matching what `DEV_SETUP.md` already describes, since
Блок 5 depends on that exact mechanism existing. Not created during this audit block to keep
Блок 1 focused on fixing/documenting rather than adding new tooling config.

### 13. [DOCUMENTED, not fixed — dead code, frontend] Four unused wire-shape fields/variants

- `buildLaneComplianceVerdict` (`risk-explanation.service.ts`) — exported, zero real callers;
  only referenced from its own spec. Already disclosed in `RISK_MODEL.md`'s own "Known gaps"
  section, so this isn't new information, just confirmation the disclosed gap is real.
- `ComplianceAssessment.expiring_soon_window_days` (`compliance-risk.service.ts`) — the backend
  does populate/send this (`risk_assessment.go`'s `ExpiringSoonWindowDays`), but no frontend
  code reads the field after receiving it.
- `ComplianceCell.verified_at` / `document_size_bytes` (and their duplicates on
  `ComplianceLegCell`/`BackendCompanyCertification`) — defined on three wire-shape interfaces,
  populated in spec fixtures, never read in any component or template (compare with the sibling
  field `document_sha256`, which *is* rendered).
- `NotEvaluatedReason`'s `'carrier_not_assigned'` / `'lead_time_missing'` variants, and
  `NotEvaluatedItem.scope: 'leg'` — full label/action copy exists in
  `risk-explanation.component.ts`/`lane-risk-analysis.service.ts`, but nothing anywhere ever
  constructs one. Every real `NotEvaluatedItem` produced today is `scope: 'stop'` with reason
  `'company_not_linked'` or `'no_data'`.

None of these are removed this round — deleting a wire-shape field/type variant has more blast
radius than a pure audit fix should carry (could be intentionally-ahead-of-schedule plumbing for
work in progress). Documented as candidates for a future cleanup pass, not acted on.

## Опечатки (typos, text issues)

No confirmed typos, mixed-language strings, or unlabeled-unit issues found. Checked: backend's
embedded `htmlUI` login page (all visible strings — headings, labels, button text, placeholders)
in `main.go`; a targeted grep across frontend `.ts`/`.html` for common English typo patterns and
stray Cyrillic in non-comment template text; the certificate/status vocabulary already covered
under "vocabulary consistency" above. This was a sampling-based check, not an exhaustive
line-by-line proofread of every UI string in both repos — treat "no typos found" as "none found
in what was checked," not a guarantee of zero remaining typos anywhere.

## Round 3's three open items — re-verified

1. **No UPDATE/DELETE on assessment snapshots via the API (immutability).** Re-verified by
   reading the route table and live-checking: `PUT`/`DELETE` on
   `/api/lanes/{id}/assessments`/`/api/assessments/{id}` return 405. Confirmed, holds.
2. **`rules_version` printed and bumped on rule changes.** Re-verified by reading the constant
   and its usage. Confirmed present and wired — but this is enforced by developer discipline,
   not by any automated check: nothing fails a build or test if the compliance engine's actual
   rules change without a human remembering to bump the constant. Flagged as a **residual
   process risk, not a demonstrated bug** (hypothesis, not fact — no failure has actually been
   observed) — worth a lint/test safeguard in a future round, not this one.
3. **Impossible-transition detection (`expired → expiring_soon` under constant rules is
   physically impossible without a `rules_version` change or a lane-config edit).** Closed with
   a permanent regression test this round:
   `TestGetLaneAssessmentDiff_ImpossibleTransitionUnderSameRules_IsFlaggedAsMismatch`
   (`assessment_diff_test.go`) — creates a real snapshot under current rules, hand-inserts an
   older snapshot tagged with a different `rules_version`, and asserts
   `GetLaneAssessmentDiff` correctly returns `RulesVersionMismatch: true` with the right
   from/to versions. Passing.

## Verified NOT bugs (false positives ruled out)

- **`company_certifications.status` (SQL, 2 values: `held`/`not_held`) vs `compliance.Status`
  (Go, 5 values) "mismatch".** Not a vocabulary bug — these are legitimately different concepts:
  the SQL column is a user-entered raw CLAIM ("do we hold this cert"), the Go type is the
  ENGINE'S COMPUTED assessment after evaluating held + document + verification + expiry. Ruled
  out after reading both call sites; no fix needed.
- **Certificate status vocabulary (`valid`/`expiring_soon`/`expired`/`not_held`/`unknown`)** —
  checked consistent between Go's `compliance.Status` constants and TypeScript's
  `ComplianceStatus` union. Identical 5 values, no drift found.
- **`GET /api/expiring` ownership scoping.** Checked ahead of Блок 2 since the prompt flags this
  exact endpoint's "affected routes" column as the highest regression risk in the merge: every
  query in `expiring.go` (`getExpiringCertifications`, `ownedLaneIDsTouchingCompany`,
  `unknownOrNotHeldAcrossOwnedLanes`) is correctly joined against `lanes.owner_id = $1/$2`
  end to end. No ownership leak found here today — the risk Блок 2 warns about is in the *merge
  itself* going forward, not in either page's current, separate state.

## Build/test status after Блок 1

- `go vet ./...`: clean.
- `gofmt -l .`: clean (one pre-existing whitespace issue in
  `certificate_documents_integrity_test.go` fixed at the start of this round).
- `go test ./...`: all passing, including the new regression test above.
- `ng build`: clean.
- `ng test` (Vitest): 144/144 passing across 13 files.

# Round 4 audit — Блок 2 (merging the certificate pages)

## What "the certificate pages" turned out to mean

There was no page literally titled "Certificates" — the closest thing was `compliance-report`'s
no-`laneId` view (sidebar: "Compliance Risk"), which was a bare picker of the caller's own lanes,
not a certificate-row table. The page with the actual row-per-certificate shape the prompt
describes (expiry date, days remaining, status, affected routes, document presence) was the
standalone `/expiring` page. Decision: `compliance-report` (no `laneId`) is the page that stays;
its lane-picker is kept (relabeled "Your Lanes", for opening one lane's full stop×cert matrix,
which is a genuinely different view this merge doesn't touch) with the `/expiring` page's table
and window-filter logic added above it. `/compliance-report/:laneId` (the per-lane matrix) was
not touched at all.

## Backend change

`expiring.go`'s `expiringCertification` wire shape gained two fields, both already computed
internally and simply not exposed before: `status` (`"expiring_soon" | "expired"` — which array
the entry is also in, restated on the entry so the merged table doesn't need positional bucket
knowledge to render a status column) and `has_document` (from the same `document_path` the
handler already selects for `compliance.CertRecord.HasDocument`). No query logic changed — the
endpoint still returns exactly `expiring_soon ∪ expired` bounded by the existing `days` param
(1-365), same as before. New test: `TestGetExpiringCertifications_EntryCarriesStatusAndHasDocument`.

**Ownership boundary** (the prompt's own flagged highest-regression-risk item): deliberately
*not* at risk here, by construction — this merge does not combine two different SQL queries into
one. `/api/expiring` was already the sole data source for the deleted page and is now also the
sole data source for the merged table; its existing ownership-scoped query and existing dedicated
test (`TestGetExpiringCertifications_OtherUsersLane_NotIncluded`, unchanged) already cover this
boundary. No new merge-of-queries risk was introduced.

## What "all" means in the window filter

The filter is `all / expired / 0-30 / 61-90` days (same four window buckets the old page already
grouped by — no new values). "All" is not a fifth bucket meaning "every certificate regardless of
status" — it means "don't filter", i.e. show every bucket the endpoint already returns (bounded by
a 90-day fetch, the same default the old page used). A comfortably-`valid` certificate expiring
more than 90 days out was never shown by the old `/expiring` page either (its whole premise was
"what needs attention soon") and still isn't shown by "all" here — this is not a regression, it's
the feature's pre-existing, intentional scope.

## What moved, what didn't

- Deleted: `src/app/pages/expiring/` (component/template/styles; it had no `.spec.ts` — no test
  coverage existed to port).
- `app.routes.ts`: `/expiring` now redirects to `/compliance-report` (bookmarks still land
  somewhere real).
- `shell.component.html`: the sidebar's "What's Expiring" link and its `expiringSoonCount()`
  badge are unchanged in behavior — only the link target changed, to
  `/compliance-report?window=0-30`.
- `unknown_or_not_held` section: carried over verbatim, always shown regardless of the window
  filter (it's its own category, not a window bucket) — survives the merge as required.
- `.expiring-window`/`.expiring-table` styles ported from the deleted page's own stylesheet into
  `compliance-report.component.css`, plus new `.cert-directory-window-filter` tab styles.

## A real bug caught during this block, not before it

The sidebar link's pre-selected window (`?window=0-30`) initially did nothing when clicked *from*
the merged page itself (as opposed to arriving fresh) — `compliance-report` is already open with
`laneId === null` most of the time this link gets clicked, and Angular reuses the existing
component instance for a same-route, query-params-only navigation, so a constructor-only
`route.snapshot.queryParamMap` read never re-ran. Fixed by subscribing to
`route.queryParamMap` (same live-subscription pattern already used for `laneId` via
`route.paramMap`) instead of a one-time snapshot read. Caught by the e2e test for this exact
scenario, not by inspection — worth noting as a concrete case where an added e2e assertion (not
just `ng build`/`ng test` staying green) found a real defect this round.

## Build/test status after Блок 2

- Backend: `go vet ./...`, `gofmt -l .`, `go test ./...` — all clean.
- Frontend: `ng build` and `ng build --configuration production` (component style budgets)  —
  both clean.
- `ng test` (Vitest): 144/144 passing (unchanged — neither page had unit test coverage before).
- `npx playwright test` (e2e, against live backend + frontend): 7/7 passing, including the
  updated/added scenarios for the merged page, the `/expiring` redirect, the window filter, and
  the sidebar pre-selection link.

# Round 4 audit — Блок 3 (publication prep)

## Discovery that changed the plan mid-block

The round's own instructions assumed neither repo had ever been pushed, and treated a local
history rewrite as therefore risk-free. Checked before rewriting (`git ls-remote origin`): both
repos already have a real GitHub `origin` (`GorginuoTWF/Project-lab-backend` and `-frontend`)
with actual pushed history — `main` (the initial commit) and an earlier snapshot of the feature
branch. The owner was asked directly given this contradicted the round's stated premise;
decision: rewrite local history now anyway, force-push over the existing public history in Блок
5 once the owner explicitly confirms publication (see that section below) — the one force-push
this whole process performs, done deliberately and only once.

## What was done

- **`.gitignore`** (both repos): added `.claude/` and `CLAUDE.md`. `git rm --cached` applied to
  both (they were tracked). Editor configs and `e2e/screenshots/` were already gitignored from
  earlier rounds — confirmed, not re-added. `.vscode/mcp.json` (frontend, tracked) was checked
  and kept: it's Angular's own official MCP server config, not an AI-assistant-session artifact.
- **`.claude/settings.json`** (both repos): created fresh, matching what the now-removed
  `docs/DEV_SETUP.md` described (allow-list for routine build/test/git-inspection commands, deny
  `git push`/`.env` reads/`evidence-storage/**` reads) — but now itself gitignored rather than
  committed, consistent with the round's own instruction to exclude all `.claude/` content from
  what gets published. Needed for real: Блок 5's "lift the push deny rule" step only makes sense
  if this file actually exists.
- **Git history rewrite** (both repos, all branches): `git filter-branch --msg-filter` stripped
  every `Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>` trailer. Interactive rebase
  wasn't used (disallowed for this session); `git filter-repo` wasn't installed in this
  environment, so `filter-branch` (fully supported, just slower/deprecated) was used instead.
  Backup refs (`refs/original/*`) and the stash were cleared and `git gc --prune=now` run
  afterward so the old, trailer-bearing commits are no longer reachable at all — verified via
  `git log --all --format='%B' | grep -iE 'co-authored|generated with'` returning empty in both
  repos. Narrative commit-body text that happens to mention "CLAUDE.md" or ".claude/" as a
  factual description of what that commit did (e.g. "Blok 0: docs/DEV_SETUP.md + gitignore for
  .claude/settings.local.json") was deliberately left alone — that's true project history, not
  a tool signature, and rewriting it would be falsifying history for a cosmetic reason.
- **`docs/DEV_SETUP.md`** (both repos): removed. Its entire subject was a committed
  `.claude/settings.json` that, per the round's own instruction, no longer exists in the
  published repo — keeping the doc would describe a file readers can't find.
- **Source comment sweep**: grepped both repos for direct AI-assistant self-references
  ("claude", "anthropic", "as an AI", "language model") outside `.md` files — one false-positive
  match ("reads as an air carrier" partially matching "as an ai"), otherwise clean. The
  pervasive "Блок N (round M)" / "Task N" / "Этап N" comment convention used throughout both
  codebases was deliberately left alone — it's a consistent, deliberate project convention for
  tracking feature provenance (this session relied on it extensively to avoid false-positive
  audit findings), not a leaked process marker.
- **README.md rewritten** (both repos): the backend's described only the original tutorial-era
  `users`-only schema and a handful of CRUD endpoints — badly stale against the real ~18-table
  compliance domain. The frontend's was the unmodified Angular CLI boilerplate with an e2e
  section grafted on, missing any description of what the app actually is. Both rewritten with
  purpose, stack, schema/page summary, API/route surface, local run, tests, and an explicit
  "what's implemented / deliberately not" split.
- **A second real bug found while writing the README**: `go run main.go` and
  `go build ... main.go` (as literally documented in README.md/RUN.md/SETUP.md) are broken —
  confirmed live (`undefined: runMigrations` and a dozen similar errors) — because the `main`
  package now spans many files, not just `main.go`. `go run .` / `go build ... .` work. Fixed in
  all three docs, plus SETUP.md's now-obsolete "manually create the `users` table" instructions
  (the real schema is migration-managed and self-creating; hand-creating one table doesn't even
  produce a working schema anymore).

## Build/test status after Блок 3

Backend: `go build ./...`, `go vet ./...`, `gofmt -l .`, `go test ./...` — all clean (gofmt also
caught 4 files with CRLF line endings introduced by `git stash`/`filter-branch` round-tripping
through Windows `core.autocrlf`; `gofmt -w` normalized them). Frontend: `ng build` clean
(unaffected — Блок 3 touched no frontend source, only `.gitignore`/README/`.claude/`).

# Round 4 audit — Блок 4 (pre-publication check)

## Full git-history secret scan — both repos, all branches

Ran `git log --all -p | grep -iE 'password|secret|jwt|api[_-]?key|postgres://|BEGIN .*PRIVATE
KEY'` (post-rewrite) plus targeted checks for `postgres://` URLs with embedded credentials, PEM
private-key blocks, and whether `.env` itself (not `.env.example`) was ever committed.

**Result: clean in both repos.** Every match is legitimate code (variable/field names like
`password`, JWT signing logic, SQL column names, connection-string *format strings* like
`"host=%s ... password=%s ..."`, test fixtures using the literal placeholder password `'x'`).
No real credentials, no real connection strings, no private-key material, no `.env` ever
committed (only `.env.example`, template values only — `DB_PASSWORD=root` is the same
already-publicly-documented local-Postgres default, not a secret). Also checked and confirmed
never tracked in either repo: `.pem`/`.key`/`.pfx`/`.p12` files, `.log` files, SQL dump/backup
files, `evidence-storage/` (backend's real upload directory, distinct from the deliberately-
committed `demo-evidence/` sample set).

## Demo data realism check

**Backend:** all demo company names (Alpha Pharma Manufacturing, Beta Cold Warehouse, Gamma
Freight Carrier, Delta Regional Distributor, Epsilon Cross-Dock Hub, Zeta Air Cargo Partners,
Theta Overland Freight, Brussels Cold Chain Partners) are invented, Greek-letter/descriptive
names — no real company. The five committed `demo-evidence/*.pdf` sample certificates were
read in full (`pdftotext`): every one carries an explicit, prominent watermark — "THIS IS A
COMPUTER-GENERATED SAMPLE DOCUMENT CREATED FOR DEMONSTRATION PURPOSES ONLY. It does not certify
any real company, site, or product, and has no legal validity." — over plausible-format but
non-real addresses tied only to the fictional companies above. Clean.

**Frontend — a real finding, not fixed, needs an owner decision:** `src/app/core/demo-data.ts`
(the `localStorage`-only lane-planning prototype's fixture data — separate from the backend's
compliance demo) names real, real-world logistics/cargo carriers throughout its route-planning
scenarios, each attached to an invented compliance status and risk score:

| Real company | Mentions | Attached fictional claims |
|---|---|---|
| UPS (Healthcare) | 9 | "Risk Low", specific hub routing decisions |
| Lufthansa Cargo | 9 | GDP + IATA CEIV certification claims, "Risk Low" |
| FedEx (Logistics/Healthcare/Express) | 5 | Same pattern |
| DHL (Supply Chain/Aviation/Express) | 5 | GDP Certified claims, charter routing |
| KLM Cargo | 3 | "Risk Low", cool-room coverage claims |
| Brussels Airlines Cargo | 3 | Export-hub routing claims |
| Swissport Pharma | 1 | Routing claim |

This is exactly the case the round's own instruction anticipated: "invented companies OK, real
logistics counterparties tied to risk scoring are NOT." Real airport/city names (JFK, Brussels
Airport, Chicago O'Hare, etc.) throughout the same file are **not** flagged here — recognizable
real geography is normal and expected for a logistics app and isn't the same category of risk
as attaching fictional compliance/risk claims to a real, identifiable company.

**Owner decision (post-Блок-4): rename.** Fixed — every real carrier name across
`demo-data.ts` and the handful of test-fixture/comment echoes of the same names elsewhere
(`lane-format.util.spec.ts`, `lane-risk-analysis.service.spec.ts`, `map-geometry.service.spec.ts`,
`route-estimate.util.spec.ts`, `search.util.spec.ts`, `site-attributes.util.spec.ts`,
`lane-builder.component.ts`, `lane-editor.component.html`, `site-attributes.util.ts`) was
renamed to an invented equivalent:

| Real (removed) | Fictional (now used) |
|---|---|
| DHL Supply Chain / Aviation / Express | Meridian Supply Chain / Aviation / Express |
| UPS Healthcare | Vantage Healthcare |
| FedEx Logistics / Healthcare / Express | Solstice Logistics / Healthcare / Express |
| Lufthansa Cargo | Nordwind Cargo |
| KLM Cargo | Tulip Air Cargo |
| Brussels Airlines Cargo | Ardennes Air Cargo |
| Swissport Pharma | Alpine Pharma Handling |
| "dhl office" (test fixture name) | "carrier office" |

Real airport/city names were left untouched (not the concern — see above). Verified afterward:
`ng build` clean, `ng test` 144/144 passing, repo-wide grep for every real carrier name and
"dhl office" returns empty across `src/` and `e2e/`.

## What will become public — summary for the owner

- Both repos' full source, after Блок 1-3's fixes, at the state described in this document.
- Git history: cleaned of Co-Authored-By trailers (Блок 3); still contains prior rounds'
  full commit-by-commit development narrative (commit messages describing what was built and
  why, in detail) — normal, expected, not a concern.
- `.claude/`, `CLAUDE.md`, `docs/DEV_SETUP.md`: excluded (gitignored/removed), never public.
- Demo credentials: `compliance-demo@example.com` / `compliance-demo-2026` — a throwaway seed
  account, explicitly documented as safe to publish (not a real credential, and its data is the
  fictional Alpha/Beta/... company set above).
- **Open item requiring an owner decision before Блок 5**: the real-carrier-name finding above.
