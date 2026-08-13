# Full-Stack User Management Application

A small full-stack demo pairing a **Go** backend (this repo) with a **PostgreSQL** database, plus its own embedded HTML login/register page served at `/`.

> **Note on the frontend:** there is a separate Angular project (`Project-lab-frontend`) in this workspace. It has grown into its own self-contained "4VISO" prototype with client-side-only data and login — it does **not** currently call this backend's API. This backend is a standalone, working demo of real Postgres + bcrypt authentication and CRUD, usable on its own (via the embedded page at `/`, or directly via the JSON endpoints below).

## Architecture

```
Browser
  │  HTTP (JSON + the embedded HTML page)
  ▼
Go Backend Server        (port 8080, configurable — see below)
  - Login / register (bcrypt-hashed passwords)
  - User CRUD (GET/POST /api/users, PUT/DELETE /api/users/{id})
  - CORS enabled
  │  SQL
  ▼
PostgreSQL Database       (port 5432 by default)
  - `users` table: id, name, email (unique), password (hashed)
```

## Features

- RESTful JSON API with full CRUD on `users`
- Real bcrypt password hashing (registration + login)
- An embedded, self-contained HTML login/register page served at `/` — no separate frontend required to try it
- PostgreSQL persistence, CORS enabled for browser clients
- All connection settings and the listen port are configurable via environment variables (no source edits needed to point at a different database or port)

## Quick Start

### 1. Database setup

See [SETUP.md](SETUP.md) for details. Quick version:

```sql
CREATE DATABASE testdb;
\c testdb
CREATE TABLE users (
  id SERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT UNIQUE,
  password TEXT NOT NULL
);
```

You don't need to insert rows manually — registering through the UI (or `POST /api/register`) creates them.

### 2. Configure (optional)

The server works with zero configuration against a local Postgres at the defaults below. To point it elsewhere, set any of:

| Variable      | Default     |
|---------------|-------------|
| `DB_HOST`     | `localhost` |
| `DB_PORT`     | `5432`      |
| `DB_USER`     | `postgres`  |
| `DB_PASSWORD` | `root`      |
| `DB_NAME`     | `testdb`    |
| `DB_SSLMODE`  | `disable`   |
| `PORT`        | `8080`      |

### 3. Run

```powershell
go run main.go
```

Then open **http://localhost:8080** for the built-in login/register page, or call the JSON API directly (see below).

## API Endpoints

| Method | Endpoint            | Description                        |
|--------|----------------------|-------------------------------------|
| POST   | `/api/register`      | Create an account (bcrypt-hashed)   |
| POST   | `/api/login`         | Log in with email + password        |
| GET    | `/api/users`         | List users (no passwords returned)  |
| POST   | `/api/users`         | Create a user                       |
| PUT    | `/api/users/{id}`    | Update a user's name/email          |
| DELETE | `/api/users/{id}`    | Delete a user                       |

## Technologies

- **Backend**: Go 1.25, `database/sql` + `lib/pq`, `golang.org/x/crypto/bcrypt`
- **Database**: PostgreSQL 12+

## Troubleshooting

See [SETUP.md](SETUP.md) and [RUN.md](RUN.md) for detailed setup and troubleshooting guides. See [MISTAKES_FIXED.md](MISTAKES_FIXED.md) for the historical log of issues fixed while this project was first built.
