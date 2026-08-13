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
plannedDeparture, expiringSoonWindow)` takes plain data in and returns a full
`(stop × requirement)` status matrix plus a summary. 11 table-driven tests in
`compliance/engine_test.go` cover every required case; `go test ./compliance/...` — 11/11 pass.

### The five statuses

| Status | Meaning |
|---|---|
| `valid` | A `held` record exists, its `expires_at` covers the stop's arrival date with a comfortable margin. |
| `expiring_soon` | Still valid *on* the arrival date, but lapses within the configurable window afterward (default 30 days). |
| `expired` | The certificate's `expires_at` is before the stop's arrival date — already lapsed by the time the shipment gets there. |
| `not_held` | A record exists with `status = 'not_held'` — confirmed absence. |
| `unknown` | No record at all, **or** a `held` record with no `expires_at`. |

### Assessed against the arrival date, not today

The engine always compares a certificate's `expires_at` to the *stop's* `expected_arrival`
(falling back to the lane's `planned_departure_date`, with the cell marked `approximate:
true`, if the stop has no arrival date recorded yet) — never to today's date. A product
doesn't reach the third company today; a certificate that reads as fine right now can lapse
long before the shipment actually arrives. This is why `expired` exists as a distinct,
more severe outcome than "looks fine at a glance".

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
`company_certifications` have no owner column — per the schema, they're a shared catalog
any authenticated user can read and maintain (the same access model the pre-existing
`/api/users` endpoints already used). `lanes` (and, through them, `lane_stops`) are the one
owner-scoped resource: every handler filters by the token's user id, and `lane_stops`
operations additionally confirm the parent lane is owned before touching anything nested
under it.

`GET /api/lanes/{id}/risk-assessment` (optional `?window_days=N`, default 30) is the main
endpoint. Its response includes, for every cell: `status`, `reason` (a human sentence, not
just the status code), `expires_at`, `evidence_source`, `assessed_against` (the date actually
used), and `approximate` (true when no `expected_arrival` was on file and the lane's
departure date was used as a fallback) — so the caller never has to ask "where did this
number come from" separately.

---

## Demo data (`migrations/0009_seed_demo_data.sql`)

One lane, four stops, one status each — login `compliance-demo@example.com` /
`compliance-demo-2026` (seed-only credential, safe in version control):

1. **Alpha Pharma Manufacturing** (manufacturer) — holds GDP, valid through 2027 → `valid`
2. **Beta Cold Warehouse** (warehouse) — holds GDP, but it expires *before* this stop's
   arrival date → `expired`
3. **Gamma Freight Carrier** (carrier) — no record at all → `unknown`
4. **Delta Regional Distributor** (distributor) — explicitly confirmed to not hold GDP →
   `not_held`

Verified end to end against the real Postgres instance after applying the migration: logging
in as the demo user and calling `GET /api/lanes/{id}/risk-assessment` returns exactly this
sequence of statuses, with `worst_stop_sequence` correctly pointing at stop 2 (Beta, `expired`).
