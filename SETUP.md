# Setup & Run Guide

## Prerequisites

1. **Go** - Download from https://golang.org/dl/
2. **Node.js & npm** - Download from https://nodejs.org/
3. **PostgreSQL** - Download from https://www.postgresql.org/download/

---

## 1. Database Setup

### Option A: Using pgAdmin (GUI)

1. Start PostgreSQL server
2. Open pgAdmin (usually runs on http://localhost:5050)
3. Create a new database called `testdb`:
   - Right-click **Databases** → **Create** → **Database**
   - Name: `testdb`
   - Click **Save**

4. Connect to `testdb` and create the `users` table:
   - Right-click the `testdb` database → **Query Tool**
   - Paste this SQL:
   ```sql
   CREATE TABLE users (
     id SERIAL PRIMARY KEY,
     name VARCHAR(255) NOT NULL
   );

   INSERT INTO users (name) VALUES ('Bob');
   INSERT INTO users (name) VALUES ('Alice');
   ```
   - Press **F5** or click **Execute** to run

### Option B: Using Command Line

**Windows (PowerShell):**
```powershell
# Start PostgreSQL (if not already running)
# The psql command should be available after installation

# Connect to default postgres database
psql -U postgres

# In the psql prompt, run:
CREATE DATABASE testdb;
\c testdb
CREATE TABLE users (
  id SERIAL PRIMARY KEY,
  name VARCHAR(255) NOT NULL
);
INSERT INTO users (name) VALUES ('Bob');
INSERT INTO users (name) VALUES ('Alice');
\q
```

**Verify connection works:**
```powershell
psql -U postgres -d testdb -c "SELECT * FROM users;"
```

---

## 2. Backend Setup & Run

### Install Go dependency
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go get github.com/lib/pq
```

### Run the backend server
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go run main.go
```

**Expected output:**
```
Connected to: testdb
Server running on http://localhost:8080
```

The backend API is now available at `http://localhost:8080/api/users`

Test it:
```powershell
# In a new PowerShell window:
curl -Uri "http://localhost:8080/api/users" -Method Get
```

---

## 3. Frontend Setup & Run

### Install dependencies
```powershell
cd c:\Users\knile\Documents\GO\sample-app\frontend
npm install
```

### Run the development server
```powershell
npm start
```

**Expected output:**
```
✔ Compiled successfully.
✔ Built in 5s.

Application bundle generation complete. [5.234 seconds]

Watch mode enabled. Watching for file changes in...
  C:/Users/knile/Documents/GO/sample-app/frontend/src

✔ Compiled successfully.
The application will be available at http://localhost:4200/
```

### Access the application
Open your browser and navigate to: **http://localhost:4200**

You should see:
- A list of users from the database (Bob, Alice)
- An input field to add new users
- Delete buttons for each user

---

## 4. How It Works

```
┌─────────────┐       HTTP       ┌──────────────┐       SQL       ┌──────────────┐
│  Angular    │ ←──────────────→ │  Go Backend  │ ←──────────────→ │ PostgreSQL   │
│  Frontend   │   JSON (REST)    │  (Port 8080) │   Database Ops   │ (Port 5432)  │
│  (Port 4200)│                  │              │                  │              │
└─────────────┘                  └──────────────┘                  └──────────────┘
```

### Operations Flow

1. **Get Users**: `GET /api/users` → Backend queries database → Returns JSON array
2. **Add User**: `POST /api/users` → Backend inserts into database → Returns new user
3. **Update User**: `PUT /api/users/{id}` → Backend updates database
4. **Delete User**: `DELETE /api/users/{id}` → Backend deletes from database

---

## Troubleshooting

### Frontend doesn't show users
- ✓ Check backend is running (`go run main.go`)
- ✓ Check database connection is working
- ✓ Open browser DevTools (F12) → Console tab for error messages

### Backend won't start
- ✓ PostgreSQL service must be running
- ✓ Check connection string in `main.go`:
  ```
  host=localhost port=5432 user=postgres password=root dbname=testdb sslmode=disable
  ```
- ✓ Verify database `testdb` exists and `users` table is created

### Port already in use
- Backend (8080): Change port in `main.go` line that says `":8080"`
- Frontend (4200): Angular usually picks next available port (4201, 4202, etc.)

---

## Summary: Quick Start Commands

**Terminal 1 - Backend:**
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go run main.go
```

**Terminal 2 - Frontend:**
```powershell
cd c:\Users\knile\Documents\GO\sample-app\frontend
npm start
```

Then open http://localhost:4200 in your browser!
