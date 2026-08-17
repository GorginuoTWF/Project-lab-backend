# Security review (Этап 6, feature/ui-fixes-and-route-estimate)

Self-audit of this backend, done alongside the rest of this branch's work. Scope: the
Go backend only (`Project-lab-backend`) — the frontend is a separate audit surface and
isn't covered here beyond noting where its behavior depends on something below.

## What was checked

- Authentication: password hashing, JWT issuance/validation, session lifetime, brute-force
  resistance on login/register.
- Authorization: the role model added earlier in this branch (Этап 1) and the
  pre-existing lane ownership model.
- Input validation on every endpoint added or touched in this branch.
- SQL injection surface (parameterization).
- File handling (certificate document upload/download — pre-existing, re-verified here).
- CORS configuration.
- Error handling (information leakage via error messages).
- Secrets handling.
- Transport security (HTTPS).

## What was found, and what was fixed

### 1. `POST /api/login` and `POST /api/register` had no rate limiting — fixed

Before this review, both endpoints could be called an unlimited number of times. Nothing
stopped credential stuffing (trying many passwords against one email) or, on the register
side, nothing stopped account-creation spam. Fixed with `rate_limit.go`:

- A plain in-memory limiter — `map[string]*rateLimitEntry` behind a `sync.Mutex`, standard
  library only, no new dependency. Fixed-window (not sliding): a documented, accepted
  simplification appropriate for slowing down abuse, not a precise quota system.
- Key = `client IP + "|" + lowercased/trimmed email` — combining both means one attacker
  spraying many target emails from one IP is throttled per-email, and one IP being used to
  attack many different accounts is throttled per-account, without one legitimate user
  on a shared IP/NAT locking out everyone else who happens to share it and use a
  *different* email.
- Limit: 5 attempts per 15-minute window, matching the task's own numbers. Every attempt
  counts (successful or failed) — this also blunts email-enumeration via response timing.
- A `429 Too Many Requests` response carries a `Retry-After` header (seconds until the
  window resets) — a well-behaved client can back off correctly instead of guessing.
- A background goroutine sweeps expired entries every `window` so an attacker cycling
  through many distinct emails can't grow the map without bound.
- **Known limitation, left as-is**: the IP is read from `r.RemoteAddr` only, never from
  `X-Forwarded-For` or similar — deliberately, since trusting a client-supplied header for
  this would let an attacker simply claim a different IP on every request and bypass the
  limiter entirely. This means the limiter is only accurate for direct connections. A real
  deployment behind a reverse proxy/load balancer would need that specific proxy's trusted
  forwarded-for header parsed explicitly (knowing which hop to trust), which this
  prototype doesn't have — noted rather than guessed at, since getting it wrong (trusting
  an untrusted hop) is worse than not having it.
- **Also left as-is**: the limiter is per-process, in-memory, not shared across instances.
  A restart resets everyone's counters, and a multi-instance deployment would let an
  attacker get 5 attempts per instance rather than 5 total. Fine for a single-process
  prototype; a real deployment would need this backed by something shared (Redis, etc.).

Tests: `rate_limit_test.go` — the limiter type directly (allows up to the limit, rejects
the next attempt with a positive `Retry-After`, resets once its window genuinely elapses,
two different keys don't share a budget), the HTTP-facing wrapper (`checkAuthRateLimit`
sends 429 + `Retry-After`), and one end-to-end test hammering the real `loginUser` handler
until it 429s.

### 2. JWT had `exp`, but an expired token was indistinguishable from a garbage one — fixed

`exp` was already present and already validated — `golang-jwt/v5`'s `MapClaims.Valid()`
rejects an expired token as part of `jwt.Parse` itself, so this half of the task's check
("does requireAuth validate `exp`") was already true before this review. What wasn't true:
`parseToken`/`requireAuth` folded every failure — bad signature, malformed token, wrong
algorithm, *and* a genuinely expired token — into the same generic `"invalid token"` /
`"Invalid or expired token"` message. Fixed:

- `parseToken` now checks `errors.Is(err, jwt.ErrTokenExpired)` (a sentinel error
  `golang-jwt/v5` exposes for exactly this) and returns a distinguishable `errTokenExpired`
  sentinel of its own in that case.
- `requireAuth` checks for that sentinel and responds `"Token has expired — please log in
  again"` for an expired token vs. `"Invalid authentication token"` for everything else —
  both still `401`, since a client can't meaningfully act differently on an
  unauthenticated request beyond "log in again" regardless of which happened; the
  distinction is in the message, for debugging/UX clarity, not a different status code or
  client-side branch.
- Confirmed this doesn't change frontend behavior: `auth.interceptor.ts` only ever checks
  `err.status === 401` before logging out and redirecting to `/auth` — it never inspects
  the response body — so both cases still trigger the exact same (correct) logout flow.
- **Also tightened while in this area**: `tokenLifetime` was 24h; changed to 8h. A
  leaked/logged token is now only useful for one working session's worth of time rather
  than a full day. There is still no refresh mechanism and no server-side session to
  revoke (the token is fully stateless) — logging out is still purely client-side (the
  frontend drops the token); an already-issued token remains valid until it naturally
  expires even after "logout". This was true before and is unchanged; a real system
  wanting actual revocation would need a server-side session/blocklist, out of scope here.

Tests: `auth_test.go` — `parseToken` distinguishes expired / malformed / wrong-signature /
valid tokens (four cases); `requireAuth`'s HTTP responses for expired vs. invalid have
different bodies, both `401`.

Verified live: minted an already-expired token signed with the running server's own
`JWT_SECRET` (via a throwaway `go run` script, not through the normal login flow, since
waiting 8 hours for a real one to expire wasn't practical) — confirmed
`"Token has expired — please log in again"` (401) vs. a garbage token's `"Invalid
authentication token"` (401).

## What was checked and found already adequate (no change made)

- **Password hashing**: bcrypt (`golang.org/x/crypto/bcrypt`), unsalted-manually (bcrypt
  salts internally) — appropriate, not a hand-rolled scheme.
- **SQL injection**: every query in this codebase uses `$1`/`$2`-style parameterization;
  grepped for any `fmt.Sprintf`/string-concatenation building a query with request data
  interpolated directly — found none. The one place SQL is built dynamically
  (`IN ($1,$2,$3)`-style placeholder lists in `risk_assessment.go`/`expiring.go`) only ever
  interpolates the *placeholder tokens themselves* (`$1`, `$2`, ...), never the values,
  which are always passed through `args ...any` to the driver.
- **Path traversal on certificate documents**: `resolveEvidencePath` (pre-existing,
  `certificate_documents.go`) resolves a DB-supplied relative path against the configured
  evidence root and rejects anything that resolves outside it — already covered by its own
  test (`TestResolveEvidencePathRejectsTraversal`), re-read and confirmed still correct;
  the new `document/integrity` endpoint (Этап 3) reuses this same function rather than
  re-implementing path handling.
- **File upload validation** (`uploadCertificationDocument`): signature-checked (`%PDF-`
  magic bytes, not client-supplied Content-Type or filename — both spoofable), size-capped
  at 10 MiB via `http.MaxBytesReader`, stored under a content-hash-derived filename (the
  client's original filename is never used for anything, including never trusted as a
  path component).
- **Error handling**: `serverError` logs the real error server-side and returns a generic
  `"Internal server error"` to the client for every unexpected failure — no raw DB error
  strings, driver messages, or stack traces are ever sent over the wire. Confirmed this
  pattern is used consistently in every new handler added this branch, not just
  pre-existing ones.
- **CORS**: scoped to a single configurable origin (`CORS_ORIGIN` env var, defaulting to
  `http://localhost:4200`, i.e. the dev frontend) — not a wildcard `*`. Already correct.
- **Ownership scoping**: lanes, lane-derived resources (stops, legs, assessments), and now
  `/api/expiring` (Этап 4) all filter by the caller's `owner_id`/lane ownership and return
  `404` (not `403`) for another user's resource — doesn't reveal whether the resource
  exists at all to someone who doesn't own it. Verified live for every new endpoint this
  branch added.
- **Role enforcement** (Этап 1): re-confirmed live during this review that `companies`,
  `certification-types`, `products`, and `company_certifications` writes (including
  document upload) all correctly 403 a plain `user` account and succeed for `auditor_qa`/
  `admin`.

## Consciously left as-is, and why

- **No HTTPS in local development.** This is a `localhost` prototype — TLS termination
  belongs at a reverse proxy/load balancer in any real deployment, not hand-rolled into
  this Go server. Running plaintext HTTP locally is standard practice and not something to
  "fix" here; flagging only so it's not silently assumed to be production-ready as-is.
- **JWT secret and DB password have `.env`/env-var-driven config, with a documented
  non-production DB password default (`root`)** for zero-config local setup — matches how
  the rest of this codebase already handles configuration (see `RUN.md`/`SETUP.md`).
  `JWT_SECRET` specifically has **no default at all** and the process refuses to start
  without one (`requireJWTSecret`, pre-existing) — the one secret that actually can't have
  a safe placeholder default was already handled correctly before this review.
- **Minimum password length (6 characters)** is unchanged — genuinely weak by modern
  standards, but changing it wasn't asked for in this review and isn't a rate-limiting/JWT
  concern; noting it here as a known gap rather than silently leaving it undocumented.
- **No account lockout beyond rate limiting** (e.g. no "lock this account after N failed
  attempts regardless of time window") — the 5-per-15-minutes throttle covers the brute-
  force case the task asked about; a persistent lockout is a different, heavier mechanism
  (with its own denial-of-service risk — an attacker deliberately locking out a real user)
  that wasn't part of this ask.
- **No per-company ownership on the shared catalog** (`companies`, `certification_types`,
  `products`, `company_certifications`) beyond the Этап 1 role tier — already documented
  as a known limitation in `docs/COMPLIANCE_RISK.md`'s "Known limitations" section; not
  re-litigated here since it's a modeling decision (this schema has no concept of "which
  company does this user represent"), not a security bug to patch in an audit pass.
