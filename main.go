package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"

	_ "github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

// ── embedded UI ──────────────────────────────────────────────────────────────

const htmlUI = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Access</title>
  <base href="/">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <link href="https://fonts.googleapis.com/css2?family=Cormorant+Garamond:ital,wght@0,300;0,400;0,600;1,300;1,400&family=DM+Mono:wght@300;400&display=swap" rel="stylesheet">
  <style>
    *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }

    :root {
      --ink:     #1a1612;
      --paper:   #f5f0e8;
      --gold:    #b8973a;
      --gold-lt: #d4b45a;
      --rust:    #b04a2a;
      --muted:   #7a7166;
      --line:    #d4cec4;
    }

    html, body {
      min-height: 100%;
      background: var(--paper);
      color: var(--ink);
      font-family: 'Cormorant Garamond', Georgia, serif;
    }

    body::after {
      content: '';
      position: fixed;
      inset: 0;
      background-image: url("data:image/svg+xml,%3Csvg viewBox='0 0 200 200' xmlns='http://www.w3.org/2000/svg'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='0.75' numOctaves='4' stitchTiles='stitch'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)' opacity='1'/%3E%3C/svg%3E");
      opacity: .035;
      pointer-events: none;
      z-index: 9999;
    }

    .page {
      min-height: 100vh;
      display: grid;
      grid-template-columns: 1fr 1fr;
    }

    .left {
      background: var(--ink);
      color: var(--paper);
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      padding: 56px 52px;
      position: relative;
      overflow: hidden;
    }
    .left::before {
      content: '';
      position: absolute;
      bottom: -120px; left: -80px;
      width: 420px; height: 420px;
      border-radius: 50%;
      border: 1px solid #ffffff12;
    }
    .left::after {
      content: '';
      position: absolute;
      bottom: -60px; left: -140px;
      width: 540px; height: 540px;
      border-radius: 50%;
      border: 1px solid #ffffff08;
    }

    .brand { position: relative; z-index: 1; }

    .brand-mark {
      display: inline-block;
      width: 36px; height: 36px;
      border: 1px solid var(--gold);
      margin-bottom: 32px;
      position: relative;
    }
    .brand-mark::after {
      content: '';
      position: absolute;
      inset: 5px;
      background: var(--gold);
      opacity: .4;
    }

    .brand-name {
      font-size: .68rem;
      letter-spacing: .3em;
      text-transform: uppercase;
      color: var(--gold);
      font-family: 'DM Mono', monospace;
      font-weight: 300;
      margin-bottom: 48px;
    }

    .left-headline {
      font-size: clamp(2.6rem, 4vw, 3.8rem);
      font-weight: 300;
      line-height: 1.1;
      letter-spacing: -.01em;
    }
    .left-headline em { font-style: italic; color: var(--gold-lt); }

    .left-foot { position: relative; z-index: 1; }
    .left-foot p {
      font-family: 'DM Mono', monospace;
      font-size: .65rem;
      letter-spacing: .18em;
      text-transform: uppercase;
      color: #ffffff44;
      line-height: 2;
    }

    .right {
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 56px 48px;
    }

    .form-wrap { width: 100%; max-width: 360px; }

    .tabs {
      display: flex;
      border-bottom: 1px solid var(--line);
      margin-bottom: 40px;
    }

    .tab {
      font-family: 'DM Mono', monospace;
      font-size: .7rem;
      letter-spacing: .2em;
      text-transform: uppercase;
      padding: 12px 0;
      margin-right: 32px;
      color: var(--muted);
      background: none;
      border: none;
      border-bottom: 2px solid transparent;
      margin-bottom: -1px;
      cursor: pointer;
      transition: color .2s, border-color .2s;
    }
    .tab.active { color: var(--ink); border-bottom-color: var(--gold); }
    .tab:hover:not(.active) { color: var(--ink); }

    .form-panel { display: none; }
    .form-panel.active {
      display: block;
      animation: fadeUp .35s ease;
    }
    @keyframes fadeUp {
      from { opacity: 0; transform: translateY(10px); }
      to   { opacity: 1; transform: translateY(0); }
    }

    .form-title {
      font-size: 2rem;
      font-weight: 300;
      letter-spacing: -.01em;
      margin-bottom: 6px;
    }
    .form-title em { font-style: italic; color: var(--gold); }

    .form-desc {
      font-family: 'DM Mono', monospace;
      font-size: .65rem;
      letter-spacing: .15em;
      text-transform: uppercase;
      color: var(--muted);
      margin-bottom: 36px;
    }

    .field { margin-bottom: 22px; position: relative; }

    .field label {
      display: block;
      font-family: 'DM Mono', monospace;
      font-size: .63rem;
      letter-spacing: .2em;
      text-transform: uppercase;
      color: var(--muted);
      margin-bottom: 8px;
      transition: color .2s;
    }
    .field:focus-within label { color: var(--gold); }

    .field input {
      width: 100%;
      background: transparent;
      border: none;
      border-bottom: 1px solid var(--line);
      color: var(--ink);
      font-family: 'Cormorant Garamond', serif;
      font-size: 1.05rem;
      padding: 10px 0;
      outline: none;
      transition: border-color .25s;
      border-radius: 0;
    }
    .field input::placeholder { color: var(--line); }
    .field input:focus { border-bottom-color: transparent; }

    .field::after {
      content: '';
      position: absolute;
      bottom: 0; left: 0;
      width: 0; height: 1px;
      background: var(--gold);
      transition: width .3s ease;
    }
    .field:focus-within::after { width: 100%; }

    .submit {
      width: 100%;
      margin-top: 12px;
      padding: 15px 24px;
      font-family: 'DM Mono', monospace;
      font-size: .72rem;
      letter-spacing: .25em;
      text-transform: uppercase;
      background: var(--ink);
      color: var(--paper);
      border: none;
      cursor: pointer;
      position: relative;
      overflow: hidden;
    }
    .submit::before {
      content: '';
      position: absolute;
      inset: 0;
      background: var(--gold);
      transform: translateX(-101%);
      transition: transform .35s cubic-bezier(.22,1,.36,1);
    }
    .submit:hover::before { transform: translateX(0); }
    .submit span { position: relative; z-index: 1; }

    .divider {
      display: flex;
      align-items: center;
      gap: 16px;
      margin: 28px 0;
      color: var(--line);
      font-family: 'DM Mono', monospace;
      font-size: .6rem;
      letter-spacing: .2em;
    }
    .divider::before, .divider::after { content: ''; flex: 1; height: 1px; background: var(--line); }

    #toast {
      position: fixed;
      top: 28px; right: 28px;
      z-index: 1000;
      font-family: 'DM Mono', monospace;
      font-size: .7rem;
      letter-spacing: .1em;
      padding: 14px 22px;
      border-left: 3px solid var(--gold);
      background: var(--ink);
      color: var(--paper);
      max-width: 300px;
      opacity: 0;
      transform: translateX(20px);
      transition: opacity .3s, transform .3s;
      pointer-events: none;
    }
    #toast.error { border-left-color: var(--rust); }
    #toast.show  { opacity: 1; transform: translateX(0); }
    #toast .toast-label {
      font-size: .55rem;
      letter-spacing: .25em;
      text-transform: uppercase;
      color: var(--gold);
      display: block;
      margin-bottom: 4px;
    }
    #toast.error .toast-label { color: var(--rust); }

    @media (max-width: 720px) {
      .page { grid-template-columns: 1fr; }
      .left { display: none; }
      .right { padding: 48px 28px; }
    }
  </style>
</head>
<body>

<div class="page">

  <div class="left">
    <div class="brand">
      <div class="brand-mark"></div>
      <div class="brand-name">Secure Access</div>
      <h1 class="left-headline">Your identity,<br><em>verified.</em></h1>
    </div>
    <div class="left-foot">
      <p>End-to-end encrypted</p>
      <p>PostgreSQL backed</p>
      <p>API server on the same host</p>
    </div>
  </div>

  <div class="right">
    <div class="form-wrap">

      <div class="tabs">
        <button class="tab active" onclick="switchTab('login')">Sign in</button>
        <button class="tab"        onclick="switchTab('register')">Register</button>
      </div>

      <div class="form-panel active" id="panel-login">
        <div class="form-title">Welcome <em>back</em></div>
        <div class="form-desc">Enter your credentials to continue</div>
        <div class="field">
          <label>Email address</label>
          <input id="loginEmail" type="email" placeholder="you@example.com" autocomplete="off">
        </div>
        <div class="field">
          <label>Password</label>
          <input id="loginPassword" type="password" placeholder="••••••••">
        </div>
        <button class="submit" onclick="login()"><span>Authenticate &#8594;</span></button>
        <div class="divider">or</div>
        <div style="text-align:center;font-family:'DM Mono',monospace;font-size:.65rem;letter-spacing:.1em;color:var(--muted)">
          No account? <a href="#" onclick="switchTab('register')" style="color:var(--gold);text-decoration:none">Register here</a>
        </div>
      </div>

      <div class="form-panel" id="panel-register">
        <div class="form-title">Create an <em>account</em></div>
        <div class="form-desc">Fill in the details below</div>
        <div class="field">
          <label>Full name</label>
          <input id="regName" type="text" placeholder="Anthony" autocomplete="off">
        </div>
        <div class="field">
          <label>Email address</label>
          <input id="regEmail" type="email" placeholder="you@example.com" autocomplete="off">
        </div>
        <div class="field">
          <label>Password</label>
          <input id="regPassword" type="password" placeholder="••••••••">
        </div>
        <button class="submit" onclick="register()"><span>Create account &#8594;</span></button>
        <div class="divider">or</div>
        <div style="text-align:center;font-family:'DM Mono',monospace;font-size:.65rem;letter-spacing:.1em;color:var(--muted)">
          Have an account? <a href="#" onclick="switchTab('login')" style="color:var(--gold);text-decoration:none">Sign in</a>
        </div>
      </div>

    </div>
  </div>
</div>

<div id="toast">
  <span class="toast-label" id="toast-label">Notice</span>
  <span id="toast-msg"></span>
</div>

<script>
  function switchTab(name) {
    document.querySelectorAll('.tab').forEach((t, i) => {
      t.classList.toggle('active', (i === 0) === (name === 'login'));
    });
    document.querySelectorAll('.form-panel').forEach(p => p.classList.remove('active'));
    document.getElementById('panel-' + name).classList.add('active');
  }

  let toastTimer;
  function toast(msg, type) {
    const el    = document.getElementById('toast');
    const label = document.getElementById('toast-label');
    const body  = document.getElementById('toast-msg');
    label.textContent = type === 'error' ? 'Error' : 'Success';
    body.textContent  = msg;
    el.className = 'show ' + (type === 'error' ? 'error' : '');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.className = '', 3500);
  }

  async function register() {
    const name     = document.getElementById('regName').value.trim();
    const email    = document.getElementById('regEmail').value.trim();
    const password = document.getElementById('regPassword').value;
    if (!name || !email || !password) { toast('All fields are required.', 'error'); return; }
    try {
      const res  = await fetch('/api/register', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, email, password })
      });
      const data = await res.json();
      if (!res.ok) { toast(data || 'Registration failed.', 'error'); return; }
      toast('Account created — welcome, ' + data.name + '.', 'success');
      switchTab('login');
    } catch { toast('Connection error.', 'error'); }
  }

  async function login() {
    const email    = document.getElementById('loginEmail').value.trim();
    const password = document.getElementById('loginPassword').value;
    if (!email || !password) { toast('All fields are required.', 'error'); return; }
    try {
      const res  = await fetch('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email, password })
      });
      const data = await res.json();
      if (!res.ok) { toast(data || 'Invalid credentials.', 'error'); return; }
      toast('Welcome back, ' + data.user.name + '.', 'success');
    } catch { toast('Connection error.', 'error'); }
  }
</script>

</body>
</html>`

// ── types ─────────────────────────────────────────────────────────────────────

type User struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Email    *string `json:"email"`
	Password string  `json:"password,omitempty"`
}

var db *sql.DB

// ── database ──────────────────────────────────────────────────────────────────

func initDB() {
	var err error
	connStr := "host=localhost port=5432 user=postgres password=root dbname=testdb sslmode=disable"
	db, err = sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal(err)
	}
	if err = db.Ping(); err != nil {
		log.Fatal(err)
	}

	// Create table if not exists
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id SERIAL PRIMARY KEY,
			name TEXT NOT NULL,
			email TEXT UNIQUE,
			password TEXT NOT NULL
		)
	`)
	if err != nil {
		log.Fatal(err)
	}

	log.Println("Connected to database")
}

// ── handlers ──────────────────────────────────────────────────────────────────

func serveUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(htmlUI))
}

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func checkPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func registerUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var user User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if user.Email == nil || *user.Email == "" {
		http.Error(w, "Email is required", http.StatusBadRequest)
		return
	}

	hashedPassword, err := hashPassword(user.Password)
	if err != nil {
		http.Error(w, "Failed to hash password", http.StatusInternalServerError)
		return
	}

	err = db.QueryRow(
		"INSERT INTO users(name, email, password) VALUES($1, $2, $3) RETURNING id",
		user.Name, *user.Email, hashedPassword,
	).Scan(&user.ID)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "Email already exists", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	user.Password = ""
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(user)
}

func loginUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var credentials struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	var user User
	var hashedPassword string
	err := db.QueryRow(
		"SELECT id, name, email, password FROM users WHERE email=$1",
		credentials.Email,
	).Scan(&user.ID, &user.Name, &user.Email, &hashedPassword)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Invalid email or password", http.StatusUnauthorized)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if !checkPasswordHash(credentials.Password, hashedPassword) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	user.Password = ""
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Login successful",
		"user":    user,
	})
}

// ── user CRUD handlers ───────────────────────────────────────────────────────

func getUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rows, err := db.Query("SELECT id, name, email FROM users")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(users)
}

func createUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var u User
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if u.Email == nil || *u.Email == "" {
		http.Error(w, "Email is required", http.StatusBadRequest)
		return
	}

	hashedPassword, err := hashPassword(u.Password)
	if err != nil {
		http.Error(w, "Failed to hash password", http.StatusInternalServerError)
		return
	}

	err = db.QueryRow(
		"INSERT INTO users(name, email, password) VALUES($1, $2, $3) RETURNING id",
		u.Name, *u.Email, hashedPassword,
	).Scan(&u.ID)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "Email already exists", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	u.Password = ""
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(u)
}

func updateUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPut {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// path: /api/users/{id}
	idStr := strings.TrimPrefix(r.URL.Path, "/api/users/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	var u User
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	var args []interface{}
	query := "UPDATE users SET name=$1"
	args = append(args, u.Name)

	if u.Email != nil {
		query += ", email=$2"
		args = append(args, *u.Email)
		query += " WHERE id=$3"
		args = append(args, id)
	} else {
		query += " WHERE id=$2"
		args = append(args, id)
	}

	result, err := db.Exec(query, args...)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "Email already exists", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}
	u.ID = id
	json.NewEncoder(w).Encode(u)
}

func deleteUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/users/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	result, err := db.Exec("DELETE FROM users WHERE id=$1", id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── middleware ────────────────────────────────────────────────────────────────

func enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// allow browser-based clients from any origin to talk to us
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ── main ──────────────────────────────────────────────────────────────────────

func main() {
	initDB()
	defer db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/", serveUI)
	// authentication endpoints
	mux.HandleFunc("/api/register", registerUser)
	mux.HandleFunc("/api/login", loginUser)

	// user management (CRUD)
	mux.HandleFunc("/api/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getUsers(w, r)
			return
		}
		if r.Method == http.MethodPost {
			createUser(w, r)
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("/api/users/", func(w http.ResponseWriter, r *http.Request) {
		// trailing slash route: includes id
		switch r.Method {
		case http.MethodPut:
			updateUser(w, r)
		case http.MethodDelete:
			deleteUser(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})

	log.Println("Auth server running on http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", enableCORS(mux)))
}
