# How to Run Frontend & Backend

## Prerequisites Check

Before running, ensure you have:

- ✅ **Go** installed: `go version` (should be 1.21+)
- ✅ **Node.js/npm** installed: `node -v` and `npm -v` (should be 18+)
- ✅ **PostgreSQL** installed and running
- ✅ **Database created**: `testdb` with `users` table
- ✅ See SETUP.md for database setup if not done

---

## Method 1: Run in VS Code Integrated Terminal

### Step 1: Open VS Code
```powershell
cd c:\Users\knile\Documents\GO\sample-app
code .
```

### Step 2: Split Terminal (Run Both Simultaneously)

1. **Open Terminal 1 (Backend):**
   - Press `Ctrl + '` (backtick) to open terminal
   - Or go to View → Terminal

2. **Run Backend:**
   ```powershell
   go run main.go
   ```
   
   ✅ You should see:
   ```
   Connected to: testdb
   Server running on http://localhost:8080
   ```

3. **Open Terminal 2 (Frontend):**
   - In the integrated terminal, click the `+` icon or press `Ctrl + Shift + '`
   - Or use View → Terminal and split

4. **Run Frontend:**
   ```powershell
   cd frontend
   npm start
   ```
   
   ✅ You should see:
   ```
   ✔ Compiled successfully.
   The application will be available at http://localhost:4200/
   ```

5. **Access the Application:**
   - Open browser: http://localhost:4200
   - You should see users list (Bob, Alice)
   - You can add/delete users in real-time

---

## Method 2: Run in Separate PowerShell Windows (Easiest)

### Window 1: Backend
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go run main.go
```

Wait for:
```
Connected to: testdb
Server running on http://localhost:8080
```

### Window 2: Frontend
```powershell
cd c:\Users\knile\Documents\GO\sample-app\frontend
npm start
```

Wait for:
```
✔ Compiled successfully.
The application will be available at http://localhost:4200/
```

### Open Browser
Navigate to: **http://localhost:4200**

---

## Method 3: Run Using Go Binary

### Build the backend first:
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go build -o bin/app.exe main.go
```

### Run the binary:
```powershell
.\bin\app.exe
```

### Separately, run frontend:
```powershell
cd frontend
npm start
```

---

## Verification

### Check if backend is running:
```powershell
curl http://localhost:8080/api/users
```

Should return JSON array of users:
```json
[
  {"id": 1, "name": "Bob"},
  {"id": 2, "name": "Alice"}
]
```

### Check if frontend is accessible:
Open http://localhost:4200 in browser
Should display user list with add/delete functionality

---

## Troubleshooting

### Backend won't start
**Error**: `error: cannot connect to server`

**Fix**: Check PostgreSQL is running
```powershell
# PostgreSQL might need to start (Windows)
# Open Services or try:
postgres -D "C:\Program Files\PostgreSQL\15\data"
```

### Port already in use
**Error**: `listen tcp :8080: bind: An attempt was made to use a socket address that is not valid.`

**Fix**: Change port in main.go:
```go
// Change this line:
log.Fatal(http.ListenAndServe(":8080", enableCORS(mux)))
// To:
log.Fatal(http.ListenAndServe(":9090", enableCORS(mux)))

// Then update frontend to use new port in user.service.ts:
private baseUrl = 'http://localhost:9090/api/users';
```

### Frontend doesn't show users
**Error**: Browser shows empty list

**Fix**: 
1. Open DevTools (F12)
2. Check Console tab for errors
3. Check Network tab - make sure requests are going to `localhost:8080`
4. Verify backend is running

### npm install fails
**Error**: `ERR! code EACCES`

**Fix**:
```powershell
# Clear npm cache
npm cache clean --force

# Then try again
npm install
```

---

## Stop Running

### Stop Backend (Terminal with backend)
Press `Ctrl + C`

### Stop Frontend (Terminal with frontend)
Press `Ctrl + C`

---

## Summary: Quick Copy-Paste Commands

**Terminal 1 (Backend):**
```powershell
cd c:\Users\knile\Documents\GO\sample-app
go run main.go
```

**Terminal 2 (Frontend):**
```powershell
cd c:\Users\knile\Documents\GO\sample-app\frontend
npm start
```

**Then open browser:**
```
http://localhost:4200
```

That's it! ✅
