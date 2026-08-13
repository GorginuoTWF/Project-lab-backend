# Setup Guide

## Prerequisites

1. **Go** — https://golang.org/dl/
2. **PostgreSQL** — https://www.postgresql.org/download/

---

## 1. Database Setup

### Using pgAdmin (GUI)

1. Start PostgreSQL.
2. In pgAdmin, create a database named `testdb`.
3. Open a Query Tool on `testdb` and run:
   ```sql
   CREATE TABLE users (
     id SERIAL PRIMARY KEY,
     name TEXT NOT NULL,
     email TEXT UNIQUE,
     password TEXT NOT NULL
   );
   ```
   You don't need to insert any rows by hand — registering an account (through the UI at `/` or `POST /api/register`) creates them with a properly hashed password. The server also creates this table automatically on startup if it doesn't already exist, so this step is a fallback, not a requirement.

### Using the command line (Windows PowerShell)

```powershell
psql -U postgres
```

```sql
CREATE DATABASE testdb;
\c testdb
CREATE TABLE users (
  id SERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT UNIQUE,
  password TEXT NOT NULL
);
\q
```

Verify:

```powershell
psql -U postgres -d testdb -c "SELECT id, name, email FROM users;"
```

---

## 2. Backend Setup & Run

```powershell
go mod tidy
go run main.go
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
go run main.go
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
- **Login**: `POST /api/login` → looks up by email → compares bcrypt hash → returns the user on success
- **List users**: `GET /api/users`
- **Create/Update/Delete**: `POST /api/users`, `PUT /api/users/{id}`, `DELETE /api/users/{id}`

---

## Troubleshooting

### Backend won't start
- Confirm Postgres is running and reachable.
- Confirm `testdb` exists (the `users` table is created automatically if missing).
- If you changed any DB settings from the defaults, confirm the matching `DB_*` environment variables are set (see README.md) — the startup error message names exactly which ones to check.

### Port already in use
Set `$env:PORT = "9090"` (or any free port) before `go run main.go` — no code changes needed.

---

## About the frontend

This repo is backend-only. The Angular app lives in the sibling `Project-lab-frontend` project and currently runs as an independent, self-contained prototype (its own local-only login and data) — it does not call this backend today. Each project can be set up and run on its own.
