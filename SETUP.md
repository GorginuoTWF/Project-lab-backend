# Setup Guide

## Prerequisites

1. **Go** — https://golang.org/dl/
2. **PostgreSQL** — https://www.postgresql.org/download/

---

## 1. Database Setup

The schema (users, companies, certification types, products, lanes, stops,
legs, certifications, assessment snapshots — 25+ migrations, see
`migrations/`) is created automatically on first run by the app's own
migration runner (`migrations.go`) — every `.sql` file in `migrations/` is
applied in order and tracked in a `schema_migrations` table, so re-running
the server never re-applies anything twice. **No manual `CREATE TABLE` is
needed or expected** — only an empty database for the migrations to run
against.

### Using pgAdmin (GUI)

1. Start PostgreSQL.
2. In pgAdmin, create an empty database named `testdb`. That's it — don't
   create any tables by hand; the first `go run .` (below) creates the
   whole schema.

### Using the command line (Windows PowerShell)

```powershell
psql -U postgres -c "CREATE DATABASE testdb;"
```

Verify after the first run (see section 2 below):

```powershell
psql -U postgres -d testdb -c "SELECT filename FROM schema_migrations ORDER BY filename;"
```

---

## 2. Backend Setup & Run

```powershell
go mod tidy
go run .
```

Expected output:

```
Connected to database
Auth server running on http://localhost:8080
```

If your Postgres isn't using the defaults (`localhost:5432`, user `postgres`, password `root`, database `testdb`), set environment variables first — see [README.md](README.md) for the full list:

```powershell
$env:DB_USER = "postgres"
$env:DB_PASSWORD = "your-actual-password"
$env:DB_NAME = "testdb"
go run .
```

Test it:

```powershell
curl -Uri "http://localhost:8080/api/users" -Method Get
```

---

## 3. How It Works

```
Browser  ──HTTP (JSON / embedded HTML page)──►  Go Backend (:8080)  ──SQL──►  PostgreSQL (:5432)
```

- **Register**: `POST /api/register` → password is bcrypt-hashed → inserted → returns the created user (without the password)
- **Login**: `POST /api/login` → looks up by email → compares bcrypt hash → issues a JWT
- **List users**: `GET /api/users`
- **Create/Update/Delete**: `POST /api/users`, `PUT /api/users/{id}`, `DELETE /api/users/{id}`

That's the original user-management slice this project started as. It has since grown a much
larger compliance-risk domain on top (companies, certifications, lanes, assessment snapshots) —
see [README.md](README.md) for the full picture.

---

## Troubleshooting

### Backend won't start
- Confirm Postgres is running and reachable.
- Confirm `testdb` exists (the `users` table is created automatically if missing).
- If you changed any DB settings from the defaults, confirm the matching `DB_*` environment variables are set (see README.md) — the startup error message names exactly which ones to check.

### Port already in use
Set `$env:PORT = "9090"` (or any free port) before `go run .` — no code changes needed.

---

## About the frontend

This repo is backend-only. The Angular app lives in the sibling `Project-lab-frontend` project and currently runs as an independent, self-contained prototype (its own local-only login and data) — it does not call this backend today. Each project can be set up and run on its own.
