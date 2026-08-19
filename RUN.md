# How to Run the Backend

## Prerequisites

- **Go** installed: `go version` (1.21+; this module targets 1.25)
- **PostgreSQL** installed and running, with the `testdb` database and `users` table created — see [SETUP.md](SETUP.md)

---

## Run it

From this directory. Use `.` (the whole package), not `main.go` — the
`main` package now spans many files (`companies.go`, `lanes.go`,
`expiring.go`, etc.), so `go run main.go`/`go build main.go` alone fail
with "undefined: ..." for everything defined in a sibling file:

```powershell
go run .
```

You should see:

```
Connected to database
Auth server running on http://localhost:8080
```

Then open **http://localhost:8080** in a browser for the built-in login/register page, or hit the JSON API directly:

```powershell
curl -Uri "http://localhost:8080/api/users" -Method Get
```

## Building a binary

```powershell
go build -o bin/app.exe .
.\bin\app.exe
```

(`bin/` and `*.exe` are gitignored — no need to commit build output.)

## Changing configuration

No source edits needed — set environment variables before running, e.g. to use a different port or point at a different database:

```powershell
$env:PORT = "9090"
$env:DB_HOST = "localhost"
$env:DB_PASSWORD = "your-password"
go run .
```

See [README.md](README.md) for the full list of variables and their defaults.

---

## Troubleshooting

### Backend won't start: "could not reach Postgres"

Postgres isn't running or reachable with the current settings. Start Postgres, and double-check `DB_HOST`/`DB_PORT`/`DB_USER`/`DB_PASSWORD`/`DB_NAME` against your actual setup (the error message lists exactly which variables to check).

### Port already in use

```
listen tcp :8080: bind: address already in use
```

Set `$env:PORT = "9090"` (or any free port) before running — see above. No code changes required.

### `go: command not found` / module errors

Make sure Go 1.21+ is installed and on your `PATH`, then run `go mod tidy` in this directory.

---

## The frontend

The Angular app in the sibling `Project-lab-frontend` project is a separate, self-contained prototype — it keeps its own data in the browser's local storage and does not call this backend. You can run and try each project independently; see that project's own README for its `ng serve` instructions.
