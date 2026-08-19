# Project-lab-backend

A Go + PostgreSQL backend for tracking **certificate compliance across a multi-company supply
chain lane** — which company on a shipment's route holds which certification, whether it's
still valid by the time the shipment gets there, and what to do about the gaps. It started as a
small user-management tutorial (bcrypt auth + CRUD, still intact) and grew a much larger
compliance-risk domain on top over several development rounds.

> **About the frontend:** the sibling `Project-lab-frontend` project (Angular) has its own
> `compliance-report`/`lane-*` pages that call this backend's compliance API directly (see its
> `core/compliance-risk.service.ts`). Its *other* pages (`lane-builder`, `lane-editor`,
> `all-lanes`, `analysis`, `lane-overview`) are a separate, self-contained prototype that keeps
> its own data in the browser's `localStorage` and does not call this backend — a deliberate,
> documented split, not an oversight. See `docs/NEXT_STEPS.md` for what porting the rest would
> take.

## Stack

- **Go 1.25**, `net/http` (no framework) — the `main` package spans many files (`main.go`,
  `companies.go`, `lanes.go`, `expiring.go`, `remediation.go`, `lane_assessments.go`, etc.), not
  just `main.go` — see [RUN.md](RUN.md) for why `go run .` (not `go run main.go`) is required.
- **PostgreSQL**, via `lib/pq`. Schema managed by a small built-in migration runner
  (`migrations.go`): every `migrations/*.sql` file is applied once, in order, tracked in a
  `schema_migrations` table — no manual `CREATE TABLE`, no external migration tool.
- **`golang-jwt/jwt/v5`** for session tokens, **`golang.org/x/crypto/bcrypt`** for password
  hashing.
- **`joho/godotenv`** — loads a local `.env` if present (gitignored; never required, every
  setting has a working default for local Postgres).

## Data model

Companies, certification types, and products are a shared catalog (no owner column — every
authenticated user reads the same catalog, same as any reference data). Lanes and everything
under them are owner-scoped.

| Table | What it holds |
|---|---|
| `users` | Account + bcrypt password hash + `role` (`user` \| `auditor_qa` \| `admin`, migration 0020) |
| `companies` | Name, country, `role` (manufacturer/warehouse/carrier/distributor), city + `storage_type` (migration 0024) |
| `certification_types` | Code/name/issuing body catalog (e.g. `GDP`, `CEIV`) |
| `products` | What's being shipped |
| `product_requirements` | Which certifications a product needs, optionally scoped to `stop`/`leg`/`both` and a specific transport mode (migration 0015) |
| `company_certifications` | Whether a company holds (`held`) or explicitly does not hold (`not_held`) a certification, with expiry, evidence document, and auditor verification (migration 0020) |
| `lanes` / `lane_stops` / `lane_legs` | A route: ordered stops (each a company) and the legs (carrier, transport mode, lead time) connecting them |
| `lane_assessments` | Frozen compliance-assessment snapshots — `rules_version` + `coverage` (migration 0026) so two snapshots can be diffed and told whether they're even comparable |

Full schema history and the reasoning behind each table lives in `migrations/*.sql`'s own
comments and `docs/COMPLIANCE_RISK.md`. `docs/PORTING_SPEC.md` covers the tables that do *not*
exist yet (see "What's not implemented" below).

## The compliance engine

`compliance/engine.go` is a pure, dependency-free Go package (no DB, no HTTP) that computes one
of five statuses — `valid` / `expiring_soon` / `expired` / `not_held` / `unknown` — for every
(stop or leg × required certification) pair on a lane. It's assessed against a **computed**
arrival estimate (`now()` plus each leg's lead time), never a stored date — see
`docs/COMPLIANCE_RISK.md` for the full model, including why `unknown` is its own outcome
(absence of evidence, not evidence of absence) rather than a synonym for "not compliant".

## API

All routes except `/`, `/api/register`, `/api/login` require `Authorization: Bearer <JWT>`
(`requireAuth`). Writes to the shared catalog (companies, certification types, products,
`company_certifications`) additionally require the `auditor_qa` or `admin` role (`requireRole`)
— an ordinary user can read everything but can't silently change another user's compliance
result by editing the catalog underneath them.

| Area | Routes |
|---|---|
| Auth | `POST /api/register`, `POST /api/login` (both rate-limited: 5 attempts / 15 min per IP+email), `GET /api/me` |
| Users | `GET/POST /api/users`, `PUT/DELETE /api/users/{id}` |
| Catalog | `GET/POST /api/companies`, `.../{id}`; same shape for `/api/certification-types`, `/api/products` |
| Certifications | `GET/POST /api/company-certifications`, `.../{id}`, `.../{id}/document` (upload/download), `.../{id}/document/integrity` (SHA-256 check), `.../{id}/verify` |
| Lanes | `GET/POST /api/lanes`, `.../{id}`, `.../{id}/stops`, `.../{id}/stops/{stopId}`, `.../{id}/legs`, `.../{id}/legs/{legId}` |
| Compliance | `GET /api/lanes/{id}/risk-assessment` (live), `.../export?format=csv`, `GET /api/expiring?days=N` (portfolio-wide, owner-scoped) |
| Snapshots | `POST/GET /api/lanes/{id}/assessments`, `GET /api/assessments/{id}`, `.../export`, `GET /api/assessments/{id}/diff?against={id}` |
| UI | `GET /` — the embedded login/register page (`main.go`'s `htmlUI` constant) |

## Local run

```powershell
go run .
```

See [SETUP.md](SETUP.md) for first-time Postgres setup and [RUN.md](RUN.md) for build/run
details. Configuration is entirely via environment variables (all optional — sane local
defaults):

| Variable | Default |
|---|---|
| `DB_HOST` | `localhost` |
| `DB_PORT` | `5432` |
| `DB_USER` | `postgres` |
| `DB_PASSWORD` | `root` |
| `DB_NAME` | `testdb` |
| `DB_SSLMODE` | `disable` |
| `PORT` | `8080` |
| `JWT_SECRET` | a fixed local-dev default — **set a real one before ever deploying this anywhere reachable** |

A seeded demo account is created by `migrations/0009_seed_demo_data.sql`:
`compliance-demo@example.com` / `compliance-demo-2026`, with a five-company lane deliberately
covering all five compliance statuses at once.

## Tests

```powershell
go vet ./...
gofmt -l .
go test ./...
```

Tests run against a real local Postgres (`testDB` helper — no mocks), each creating and
tearing down its own fixture rows. `compliance/engine_test.go` is table-driven and needs no
database at all (the engine package has none).

## What's implemented

- Real JWT auth + bcrypt, role-gated writes (`user` / `auditor_qa` / `admin`), auth rate
  limiting.
- The full compliance domain above: catalog, lanes/stops/legs, certifications with document
  upload + SHA-256 integrity check + auditor verification, the assessment engine, frozen
  snapshots with rules-version-aware diffing, CSV export, a portfolio-wide "what's expiring"
  view, and remediation suggestions for a blocked stop/leg.
- A migration-tracked schema (25+ migrations) — safe to run repeatedly, nothing re-applies.

## What's deliberately not implemented

- **No Postgres persistence for the frontend's `lane-builder`/`lane-editor`/`all-lanes`/
  `analysis`/`lane-overview` pages** — those stay `localStorage`-only in the frontend prototype.
  `docs/NEXT_STEPS.md` has the full schema/endpoint/effort plan for porting them, never
  executed — an explicit scope decision, not an oversight.
- **No fine-grained, per-company authorization** — roles are three flat tiers
  (`user`/`auditor_qa`/`admin`), not scoped to which company a user belongs to, since nothing in
  this schema models company membership.
- **No scheduled/background jobs** — nothing re-seeds demo data or re-checks expiring
  certificates on a timer; every computation happens on request.
- See `docs/PROJECT_AUDIT.md` for the latest full audit (known gaps, dead code, fixed vs.
  documented-only findings) and `docs/COMPLIANCE_RISK.md` / `docs/SECURITY_REVIEW.md` for
  domain-specific detail.
