# Compliance risk: certificate model and lane assessment

A product moves from company to company on its way to its destination. This document
describes how the system tracks which companies hold which certifications, and how it
turns that into a per-lane compliance assessment — separate from the pre-existing
*operational* risk (`risk-engine.service.ts`, route/transport factors, untouched by this
work).

---

## Schema

```sql
-- migrations/0002_companies.sql
CREATE TABLE companies (
    id SERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    country TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('manufacturer', 'warehouse', 'carrier', 'distributor')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- migrations/0003_certification_types.sql
CREATE TABLE certification_types (
    id SERIAL PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,       -- e.g. GDP, GMP, ISO_9001, CEIV_PHARMA
    name TEXT NOT NULL,
    issuing_body TEXT NOT NULL DEFAULT ''
);

-- migrations/0004_products.sql
CREATE TABLE products (
    id SERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- migrations/0005_company_certifications.sql
CREATE TABLE company_certifications (
    id SERIAL PRIMARY KEY,
    company_id INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    certification_type_id INTEGER NOT NULL REFERENCES certification_types(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'held' CHECK (status IN ('held', 'not_held')),
    issued_at DATE,
    expires_at DATE,
    reference_number TEXT NOT NULL DEFAULT '',
    evidence_source TEXT NOT NULL DEFAULT '',
    recorded_by INTEGER REFERENCES users(id),
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_company_certifications_lookup ON company_certifications (company_id, certification_type_id);

-- migrations/0006_product_requirements.sql
CREATE TABLE product_requirements (
    id SERIAL PRIMARY KEY,
    product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    certification_type_id INTEGER NOT NULL REFERENCES certification_types(id) ON DELETE CASCADE,
    UNIQUE (product_id, certification_type_id)
);

-- migrations/0007_lanes.sql
CREATE TABLE lanes (
    id SERIAL PRIMARY KEY,
    owner_id INTEGER NOT NULL REFERENCES users(id),
    product_id INTEGER REFERENCES products(id),   -- addition beyond the task's literal
                                                    -- table list; see note below
    planned_departure_date DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- migrations/0008_lane_stops.sql
CREATE TABLE lane_stops (
    id SERIAL PRIMARY KEY,
    lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL,
    company_id INTEGER NOT NULL REFERENCES companies(id),
    expected_arrival DATE,
    UNIQUE (lane_id, sequence)
);
```

(`planned_departure_date` and `lane_legs.expected_duration_hours` were later changed to
nullable by `migrations/0023_nullable_dates_and_duration.sql` — see "Assessed against a
computed arrival estimate, not today" below. The columns above are shown as originally
created for historical context.)

`lanes.product_id` is not in the task's literal table description (which only lists
"маршрут, владелец, планируемая дата отправления"). It was added because
`GET /api/lanes/{id}/risk-assessment` cannot determine which certifications are required
without knowing which product the lane carries — a lane with no product simply has an
empty requirement set (see the "no stops/no product" test case), rather than the endpoint
failing.

### How "no certificate" is distinguished from "unknown"

This is the schema's central requirement, and it's answered by *what `company_certifications`
is*, not by any single column. Three distinct states, three distinct database realities:

1. **No row at all** for a given `(company_id, certification_type_id)` pair — the system has
   never been told anything about this company and this certification. This is `unknown`: an
   absence of evidence, not evidence of absence.
2. **A row exists with `status = 'not_held'`** — someone specifically checked and recorded
   that the company does *not* hold the certification. This is a genuine, positive assertion
   (`not_held`), deliberately given its own status value rather than being represented by a
   missing row, an empty string, or a boolean `false`. A boolean `has_certification` column
   could not express this at all — `false` would be ambiguous between "confirmed absent" and
   "never checked", which is exactly the conflation the task asked to avoid.
3. **A row exists with `status = 'held'`** — a real certificate. Even here, if `expires_at`
   is `NULL`, the compliance engine (see below) still reports `unknown`, not `valid`: a claim
   of holding a certification with no verifiable expiry date isn't enough to certify anything.

---

## The compliance engine (`compliance/engine.go`)

A pure Go package — no database access, no HTTP. `AssessLane(stops, requirements, records,
assessmentDate, expiringSoonWindow)` takes plain data in and returns a full
`(stop × requirement)` status matrix plus a summary — see "Assessed against a computed
arrival estimate, not today" below for what `assessmentDate` means and how each stop's own
comparison date is derived from it. Table-driven tests in `compliance/engine_test.go` cover
every required case; `go test ./compliance/...` passes.

### The five statuses

| Status | Meaning |
|---|---|
| `valid` | A `held` record exists, its `expires_at` covers the stop's arrival date with a comfortable margin. |
| `expiring_soon` | Still valid *on* the arrival date, but lapses within the configurable window afterward (default 30 days). |
| `expired` | The certificate's `expires_at` is before the stop's arrival date — already lapsed by the time the shipment gets there. |
| `not_held` | A record exists with `status = 'not_held'` — confirmed absence. |
| `unknown` | No record at all, a `held` record with no `expires_at`, **or** a `held` record that hasn't cleared the document+verification gate below. |

### Assessed against a computed arrival estimate, not today (Блок 1, round 2)

Originally the engine compared a certificate's `expires_at` to a *stop's own*
`expected_arrival` date — a value the UI collected via a date picker per stop, falling back
to the lane's `planned_departure_date` when unset. Round 2 of the risk-explainability branch
removed every date-input field from the UI entirely (no more `DEPARTURE DATE`, no more
per-stop arrival dates) — dates are unreliable, easy-to-forget manual input for something
the app can compute itself from data it already collects.

**The new model.** `AssessLaneWithLegs(stops, legs, requirements, records, assessmentDate,
expiringSoonWindow)` — the `plannedDeparture` parameter is now literally called
`assessmentDate`: the moment the assessment itself is being run (`time.Now()` at the call
site, `risk_assessment.go`'s `computeLaneRiskAssessment` — never a value read from the
database or sent by a client). Each stop's own `assessedAgainst` is then *computed*:

```
eta(origin stop)   = assessmentDate
eta(stop N)        = eta(stop N-1) + lane_legs.expected_duration_hours (the leg arriving at stop N)
```

implemented in `compliance/engine.go`'s `computeStopETAs`, walking stops in `Sequence` order
and accumulating each connecting leg's `ExpectedDurationHours`. `lane_legs.expected_duration_hours`
already existed (`migrations/0014_lane_legs.sql`, entered per-leg in the lane builder as
"lead time") — this reuses it rather than inventing a second duration concept.

**Missing lead time is not silently zero.** `ExpectedDurationHours` is nullable
(`migrations/0023_nullable_dates_and_duration.sql` dropped its old `NOT NULL DEFAULT 0`,
which made "not entered" indistinguishable from "entered as zero hours"). If any leg between
the lane's origin and a given stop has no duration set, that stop's ETA — and every later
stop's, since the gap propagates forward — cannot be computed. Every cell for that stop is
then forced to `unknown` with the reason "cannot compute this stop's expected arrival — a
lead time is missing on an earlier leg of the route", `assessed_against` set to
`assessmentDate` itself only as a display placeholder, and `approximate: true`. This is the
same "don't substitute an average, don't count it as zero" rule the task's own Блок 1
required.

**`approximate`'s meaning changed.** It used to mean "this stop had no `expected_arrival` of
its own, the lane's `planned_departure_date` was used instead". There is no more per-stop
recorded arrival to fall back FROM, so that distinction no longer exists — every
`assessed_against` is now a computed estimate. The field is repurposed (same JSON key,
different trigger): `true` now means "this stop/leg's ETA could not be computed at all"
(the case above); `false` means the cumulative-duration computation succeeded. See
`compliance/engine.go`'s `CellAssessment.Approximate` doc comment for the authoritative
definition.

**`lanes.planned_departure_date` and `lane_stops`/`lane_legs.expected_arrival` are kept, not
dropped** (nullable columns, per the task's own "don't drop date fields" rule) — the
assessment path (`risk_assessment.go`) simply no longer reads them. A product doesn't reach
the third company at the moment someone happens to click "Evaluate Compliance"; a certificate
that reads as fine right now can lapse long before the shipment's computed arrival at a later
stop. This is still why `expired` exists as a distinct, more severe outcome than "looks fine
at a glance" — the reasoning is unchanged, only the source of the comparison date is.

### A resolved ambiguity, stated plainly

The task's own description of `expiring_soon`, as read, could be parsed as covering
"expires before arrival" as well as "expires shortly after arrival" — which would leave
`expired` with no clear meaning of its own, and would contradict the task's own test
requirement that "expires before arrival" must not read as `valid`. This was resolved as:

- expires **strictly before** the arrival date → `expired` (unambiguous, most severe: the
  shipment arrives to find it already lapsed).
- still valid **on** the arrival date but lapses within the window **after** it →
  `expiring_soon` (covers this stop, but with a thin margin — worth a heads-up).
- expires **exactly on** the arrival date → counts as still covering it (inclusive boundary:
  `expires_at` is the certificate's last valid day) → `expiring_soon`, not `expired`.

### A `held` record needs a document AND a verification, not just a claim (Task 4 hardening)

Before `feature/ui-fixes-and-route-estimate`'s Task 4, a `held` record with a plausible
`expires_at` read as `valid`/`expiring_soon`/`expired` purely on its own say-so — any
authenticated user could create a record for any company, with no attached evidence and no
review by anyone, and have it count as a real compliance pass. That gap is now closed on two
independent layers:

1. **Who can write.** Creating, updating, deleting, or verifying a `company_certifications`
   row now requires the `auditor_qa` or `admin` role (see `main.go`'s `requireRole` and
   `users.role`, migration `0020`) — not merely being logged in. Reading stays open to any
   authenticated user, unchanged. A plain `user` account (the default for every newly
   registered user) gets `403 Forbidden` on all of these; a fresh registration is the easiest
   way to see this live.
2. **What counts as evidence.** `compliance/engine.go`'s `CertRecord` now carries
   `HasDocument` and `VerifiedAt`. A `held` record only proceeds to the date-based
   `valid`/`expiring_soon`/`expired` logic once **both** are set — missing either one collapses
   the cell to `unknown`, exactly like having no record at all. `VerifiedAt` (and
   `verified_by`, migration `0020`) are stamped only by `POST /api/company-certifications/
   {id}/verify` (role-gated the same way, and itself refuses to run unless a document is
   already attached) — never accepted from `createCompanyCertification`/
   `updateCompanyCertification`'s request body, the same "server stamps it from the session"
   pattern `recorded_by` already used.

Net effect: an `auditor_qa`/`admin` can still record an unverified claim (useful — the record
exists and is visible while evidence is being gathered), but it reads as `unknown`, not
`valid`, until a document is attached and someone with that role explicitly signs off on it.

### A sixth outcome: certificates not required

Every cell so far assumes a requirement exists to check against. `feature/product-catalog`
adds a real catalog (migrations `0017`/`0018`) where several products — plain packaging
cartons, printed materials, an empty backhaul container — genuinely require nothing at all.
That is not the same thing as `unknown` (a gap that should be filled) or a lane with an
uninteresting `valid` summary (something was checked and found fine) — it's a third,
independent state: nothing needed checking in the first place.

`Summary.NoRequirements` (`no_requirements` in the JSON response) makes this explicit rather
than letting the caller infer it from `total_cells == 0`, which is ambiguous — that count is
also `0` whenever no product has been picked yet. A lane whose product has zero
`product_requirements` rows reports `no_requirements: true` with an empty `cells`/`leg_cells`,
zero `unknown_count`, and `worst_status: "valid"` — a clean, green summary, not an error or a
disguised gap.

### Summary and the worst stop

`Summary.CountByStatus` tallies every status; `UnknownCount` is also broken out on its own.
`WorstStopSequence`/`WorstStatus` identify the single most severe stop, ranked
`valid < expiring_soon < (expired ≈ not_held)` — **`unknown` is excluded from this ranking
entirely**. It never competes to be "the worst stop" and never silently reads as fine either:
it is its own category, a gap in the evidence, not a finding in either direction. A lane
where every cell is `unknown` reports `WorstStopSequence: nil` — there is nothing to point at,
only a chain that hasn't been checked yet.

---

## Endpoints (`companies.go`, `certification_types.go`, `products.go`,
`company_certifications.go`, `lanes.go`, `risk_assessment.go`)

All behind `requireAuth`. `companies`, `certification_types`, `products`, and
`company_certifications` have no owner column — per the schema, they're a shared catalog, not
scoped to whoever created a given row. Reading is open to any authenticated user. Writing
(`POST`/`PUT`/`DELETE`, plus attaching or verifying a certificate document) requires the
`auditor_qa` or `admin` role (`users.role`, migration `0020`; `requireRole`, `main.go`) — a
plain `user` account gets `403 Forbidden`. See "Known limitations" below for what this role
tier does and doesn't cover. `lanes` (and, through them, `lane_stops`) are the one
owner-scoped resource: every handler filters by the token's user id, and `lane_stops`
operations additionally confirm the parent lane is owned before touching anything nested
under it.

`GET /api/lanes/{id}/risk-assessment` (optional `?window_days=N`, default 30) is the main
endpoint. Its response includes, for every cell: `status`, `reason` (a human sentence, not
just the status code), `expires_at`, `evidence_source`, `assessed_against` (the computed ETA
actually used), and `approximate` (true when that stop/leg's ETA could not be computed at
all — see "Assessed against a computed arrival estimate, not today" above) — so the caller
never has to ask "where did this number come from" separately.

---

## Demo data (`migrations/0009_seed_demo_data.sql`, `0010_seed_expiring_soon_company.sql`)

One lane, five stops, one status each — login `compliance-demo@example.com` /
`compliance-demo-2026` (seed-only credential, safe in version control):

1. **Alpha Pharma Manufacturing** (manufacturer) — holds GDP, valid through 2027 → `valid`
2. **Beta Cold Warehouse** (warehouse) — holds GDP, but it expires *before* this stop's
   arrival date → `expired`
3. **Gamma Freight Carrier** (carrier) — no record at all → `unknown`
4. **Delta Regional Distributor** (distributor) — explicitly confirmed to not hold GDP →
   `not_held`
5. **Epsilon Cross-Dock Hub** (warehouse) — holds GDP, valid *on* arrival but lapses within
   the warning window shortly after → `expiring_soon`

Verified end to end against the real Postgres instance after applying the migration: logging
in as the demo user and calling `GET /api/lanes/{id}/risk-assessment` returns exactly this
sequence of statuses, with `worst_stop_sequence` correctly pointing at stop 2 (Beta, `expired`).

---

## Certificate evidence documents

A `company_certifications` row is a claim; nothing before this stage let anyone check the
claim against an actual document. Migration `0011_certification_documents.sql` extends the
table with an attached-file record, **all-or-nothing** by a `CHECK` constraint — a row either
has a complete document (path, MIME type, size, SHA-256 checksum, who/when uploaded) or none
of those columns at all:

```sql
-- migrations/0011_certification_documents.sql
ALTER TABLE company_certifications
    ADD COLUMN document_path TEXT,
    ADD COLUMN document_mime_type TEXT,
    ADD COLUMN document_size_bytes BIGINT,
    ADD COLUMN document_sha256 TEXT,
    ADD COLUMN document_uploaded_by INTEGER REFERENCES users(id),
    ADD COLUMN document_uploaded_at TIMESTAMPTZ;
```

The database never stores file bytes, only this metadata. Files live on disk under
`EVIDENCE_ROOT` (env var, defaults to `.`), which `certificate_documents.go` resolves
`document_path` against — `resolveEvidencePath` re-checks the resolved absolute path still
falls under that root before serving anything, so a corrupted or malicious `document_path`
can't walk the response outside the storage directory. `evidence-storage/` (gitignored —
anything genuinely uploaded through the app) and `demo-evidence/` (committed — the five
generated SAMPLE certificates below) are the two directories this applies to today.

**The checksum is not decorative.** It is computed once, at the moment a file is attached,
and never silently recomputed. If the file on disk is later swapped or corrupted independently
of this record — by a bug, a bad deploy, or someone editing the filesystem directly — a
re-check of the stored SHA-256 against the file's actual bytes will disagree, and that
disagreement is the proof the document isn't the one that was originally reviewed. This is
the same property a real regulator's registry entry is supposed to give you: the certificate
you're looking at is the certificate that was actually issued, not something that arrived at
that filename later.

`GET /api/company-certifications/{id}/document` serves the file (`requireAuth`, the stored
MIME type, and the traversal guard above). It returns a plain 404 both when the id doesn't
exist and when the record exists but has no document — the caller (the `/compliance-report`
detail panel) is expected to tell those apart using `has_document` from the risk-assessment
response rather than parsing the 404 body.

### Uploading a document (`POST /api/company-certifications/{id}/document`)

A `multipart/form-data` upload, behind `requireAuth`, scoped to an existing
`company_certifications` row (the certification's own status/dates/reference number are set
separately through the existing `POST`/`PUT /api/company-certifications` endpoints — this one
only ever touches the six `document_*` columns). Every requirement below is deliberate, not
incidental:

- **The client's filename is never used for anything** — not the storage path, not even
  recorded. The stored filename is the file's own SHA-256 hex digest (`<checksum>.pdf`),
  computed server-side after the upload is fully read into memory. Re-uploading
  byte-identical content lands on the same path — an overwrite that changes nothing.
- **File type is determined by signature, not by the client's `Content-Type` header or file
  extension**, both of which a client fully controls and neither of which is trustworthy.
  The upload is checked for the literal `%PDF-` magic bytes at the start of the content;
  anything else is rejected with `400`, regardless of what the client claimed it was.
- **Size is capped at 10 MiB**, enforced via `http.MaxBytesReader` before the body is read
  into memory — an oversized upload fails fast with `413`, not after already having been
  buffered.
- **The checksum is computed server-side, from the bytes actually received** — never trusted
  from the client — and stored alongside size, uploader (`document_uploaded_by`, from the
  authenticated request, not client-supplied), and timestamp.
- **Storage is outside the repository** (`evidence-storage/`, gitignored, under
  `EVIDENCE_ROOT`) and files are written `0644` — readable and writable, never executable —
  and are only ever read back through `serveCertificationDocument`'s `http.ServeFile`. Nothing
  in this codebase ever interprets or executes an uploaded file's contents.
- **Replacing a document is an overwrite of the row's metadata, not a version history.**
  Uploading a new file for a row that already has one updates `document_path`/`document_sha256`/
  etc. to point at the new file; the *previous* file is left on disk, unreferenced, rather than
  deleted. This was a deliberate choice over building a real version table: a mistaken replace
  doesn't destroy the prior evidence outright (the old bytes are still recoverable from
  `evidence-storage/` by anyone with filesystem access), but there is no in-app history or list
  of prior versions — only "whatever the row currently points to". A production system handling
  genuine compliance evidence would need real version tracking; this doesn't have it.

**Stated plainly, as the task asked:** as of `feature/ui-fixes-and-route-estimate`, this upload
endpoint requires the `auditor_qa` or `admin` role — a plain `user` account gets `403
Forbidden`, same as creating or editing the record it attaches to. It still has no
*per-company* restriction: an `auditor_qa`/`admin` account can attach a document — asserting
compliance evidence — to any company's certification record, including companies they have no
real relationship to. Nothing here checks "is the uploader affiliated with this company";
there is no such concept in the schema. See "Known limitations" below.

### Five SAMPLE certificates, one per status (`tools/gencerts`, `migrations/0012`)

`tools/gencerts` (`go run ./tools/gencerts`) hand-writes raw PDF bytes — no third-party
library — for four of the five statuses; the fifth (`unknown`) is deliberately left with no
document at all, since "unknown" *is* the absence of a record, not a record with a missing
file. Every generated PDF carries a large diagonal **SAMPLE — NOT A REAL CERTIFICATE**
watermark, a fictional site name/address, and the fields a real Belgian GDP certificate or
statement carries: certificate/reference number, issuing body (FAGG/AFMPS), scope,
inspection/issue/expiry dates, and references to Directive 2001/83/EC and the GDP guideline
2013/C 343/01.

| Status | Company | Document |
|---|---|---|
| `valid` | Alpha Pharma Manufacturing | `demo-evidence/gdp-alpha-valid.pdf` |
| `expiring_soon` | Epsilon Cross-Dock Hub | `demo-evidence/gdp-epsilon-expiring-soon.pdf` |
| `expired` | Beta Cold Warehouse | `demo-evidence/gdp-beta-expired.pdf` |
| `not_held` | Delta Regional Distributor | `demo-evidence/gdp-delta-statement-of-non-compliance.pdf` (a statement of non-compliance, not a certificate) |
| `unknown` | Gamma Freight Carrier | *(none — no `company_certifications` row exists at all)* |

Migration `0012_seed_certification_documents.sql` attaches the four files' exact size and
SHA-256 (verified independently with `sha256sum`, not just trusted from the generator) to
their rows, and upgrades Delta's `reference_number`/`evidence_source` from a bare "phone
audit" note to match what its actual statement document says. All company names here are
fictional — none of the five samples names a real company, including the negative-status
ones.

One repo-hygiene note worth recording: this repository has `core.autocrlf` on, which rewrites
line endings on checkout for anything Git treats as text. A PDF's own internal `/Length`
fields, and the SHA-256 hardcoded in migration 0012, both depend on the file's exact bytes —
a silent CRLF rewrite would corrupt every sample and invalidate every checksum on the next
clone. `.gitattributes` marks `*.pdf -text` specifically to prevent this; it was caught by
diffing the staged blob's hash against the hardcoded one before committing, not by inspection.

---

## Correspondence with the real EU registry (EudraGMDP)

This model was built to mirror how the EU's actual GMP/GDP compliance record-keeping works,
not invented from scratch:

- **[EudraGMDP](https://eudragmdp.ema.europa.eu/)** is the European Medicines Agency's public
  database of manufacturing, import, and wholesale distribution authorisations, GMP/GDP
  certificates, and statements of non-compliance, published by EU/EEA national competent
  authorities (for Belgium, FAGG/AFMPS) after an inspection.
- Inspections are governed by **Directive 2001/83/EC** and, for distribution specifically,
  the **[Guidelines of 5 November 2013 on Good Distribution Practice of medicinal products
  for human use (2013/C 343/01)](https://eur-lex.europa.eu/legal-content/EN/TXT/?uri=OJ:C:2013:343:TOC)**
  — the same two references printed on every generated sample certificate above.
- Critically, a competent authority's inspection produces one of exactly two outcomes: **a
  certificate** (compliant) or **a statement of non-compliance** (inspected, found lacking).
  Both are real, positive, dated records. Neither of them is what it means for a site to
  simply have *no entry in the registry at all* — that third state (never inspected, or the
  record hasn't been published) is not a verdict of any kind, just an absence.

This maps directly onto the three non-time-based statuses this system already had, without
needing a redesign:

| EudraGMDP concept | This system |
|---|---|
| Certificate on file, inspection passed | `company_certifications.status = 'held'` → `valid` / `expiring_soon` / `expired` depending on dates |
| Statement of non-compliance on file | `company_certifications.status = 'not_held'` → `not_held` |
| No registry entry for this site at all | No `company_certifications` row → `unknown` |

The `unknown` status was designed, in the earlier compliance work, specifically to never be
read as either good or bad — see "The five statuses" above. That design decision turns out to
be the correct mirror of EudraGMDP's own structure: an absent registry entry is not evidence
that a site failed an inspection, only evidence that no publishable inspection outcome exists
yet. Collapsing it into `not_held` would misrepresent "nobody has looked" as "somebody looked
and said no" — exactly the distinction the Stage 3 detail panel now states explicitly for
`unknown` cells, instead of rendering an empty document viewer.

### Known limitations, stated plainly

- **The certification catalog has role-based write access, not per-company ownership.**
  `companies`, `certification_types`, `products`, and `company_certifications` still have no
  owner column, so there is no concept of "this company's own record" to scope writes to —
  but as of `feature/ui-fixes-and-route-estimate`, reading and writing are no longer the same
  permission. Any authenticated user can still *read* the whole catalog (see "Endpoints"
  below), but creating, editing, or deleting any of these four resources — including
  attaching/verifying certificate evidence — now requires the `auditor_qa` or `admin` role
  (`users.role`, migration `0020`; enforced by `requireRole`, `main.go`). A plain `user`
  account (the default for every new registration) gets `403 Forbidden` on those writes. This
  closes the "any logged-in user can silently edit someone else's compliance result" gap, but
  it is still not per-company scoping: an `auditor_qa` account can edit *any* company's
  records, not just ones it has a real relationship to — the same limitation `company_
  certifications` already had before this change (see `docs/COMPLIANCE_RISK.md`'s own
  Task 4 section above for the fuller reasoning). A real deployment would need per-company
  or per-organization write scoping on top of this role tier before this could hold anything
  but demo data.
- **No assessment history is retained.** `GET /api/lanes/{id}/risk-assessment` is computed
  fresh on every call from the current state of `company_certifications` — there is no
  snapshot of what a lane's compliance status *was* on a past date, no audit trail of when a
  status changed, and no record of who viewed or acted on a given assessment. If a
  certificate expires between two calls, the second call simply reports the new status with
  no trace of the first. A real GDP compliance tool would need to retain assessment history
  for exactly the same reason the checksum exists: to prove what was known and when, after
  the fact.
