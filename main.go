package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

// minPasswordLength matches the minimum the client-facing forms advertise.
const minPasswordLength = 6

// tokenLifetime is how long an issued JWT stays valid. There is no refresh
// mechanism — this is a prototype, so a short-lived token is preferred
// over the convenience of a long one: a leaked/logged token is only ever
// useful for at most 8 hours, roughly one working session, rather than a
// full day (tightened from 24h during the Этап 6 security review — see
// docs/SECURITY_REVIEW.md). Logging out is purely client-side (the
// frontend drops the token); since the token itself is stateless there is
// no server-side session to invalidate either way.
const tokenLifetime = 8 * time.Hour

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
	// Role is DB-controlled (defaults to 'user') and never settable through
	// any request body — updateUser's UPDATE statement never references
	// this field, and insertUser ignores whatever a client decodes it to.
	// It's here purely so login/me/register responses can report it.
	Role string `json:"role,omitempty"`
}

var db *sql.DB

// ── database ──────────────────────────────────────────────────────────────────

// getEnv reads an environment variable, falling back to a default so the
// server still runs with zero configuration for local development.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// buildConnStr assembles the Postgres connection string entirely from
// environment variables (falling back to the previous hardcoded values),
// so changing database targets no longer requires editing and recompiling
// this file.
func buildConnStr() string {
	host := getEnv("DB_HOST", "localhost")
	port := getEnv("DB_PORT", "5432")
	user := getEnv("DB_USER", "postgres")
	password := getEnv("DB_PASSWORD", "root")
	dbname := getEnv("DB_NAME", "testdb")
	sslmode := getEnv("DB_SSLMODE", "disable")
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		host, port, user, password, dbname, sslmode,
	)
}

func initDB() {
	var err error
	db, err = sql.Open("postgres", buildConnStr())
	if err != nil {
		log.Fatalf("could not open database connection: %v", err)
	}
	if err = db.Ping(); err != nil {
		log.Fatalf(
			"could not reach Postgres: %v\ncheck DB_HOST/DB_PORT/DB_USER/DB_PASSWORD/DB_NAME/DB_SSLMODE env vars (or that Postgres is running)",
			err,
		)
	}

	migrationsDir := getEnv("MIGRATIONS_DIR", "migrations")
	if err := runMigrations(db, migrationsDir); err != nil {
		log.Fatalf("could not apply migrations: %v", err)
	}

	log.Println("Connected to database")
}

// serverError logs the real error server-side and returns a generic message
// to the client, so internal details (driver errors, schema, etc.) never
// leak over the wire.
func serverError(w http.ResponseWriter, context string, err error) {
	log.Println(context+":", err)
	http.Error(w, "Internal server error", http.StatusInternalServerError)
}

// insertUser hashes the password and inserts the row, returning either the
// created user (password cleared) or a client-safe status/message pair.
// Shared by registerUser and createUser, which previously duplicated this
// hash+insert+conflict-check logic.
func insertUser(name, email, password string) (User, int, string) {
	hashedPassword, err := hashPassword(password)
	if err != nil {
		log.Println("hashPassword error:", err)
		return User{}, http.StatusInternalServerError, "Failed to process password"
	}

	var u User
	u.Name = name
	u.Email = &email
	err = db.QueryRow(
		"INSERT INTO users(name, email, password) VALUES($1, $2, $3) RETURNING id, role",
		name, email, hashedPassword,
	).Scan(&u.ID, &u.Role)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			return User{}, http.StatusConflict, "Email already exists"
		}
		log.Println("insertUser db error:", err)
		return User{}, http.StatusInternalServerError, "Failed to create user"
	}
	return u, http.StatusCreated, ""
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

// ── JWT auth ──────────────────────────────────────────────────────────────────

type contextKey string

const userIDContextKey contextKey = "userID"
const userRoleContextKey contextKey = "userRole"

// jwtSecret is read once at startup (see requireJWTSecret in main) and kept
// here so createToken/parseToken don't re-read the environment on every
// request. There is no default — an unset JWT_SECRET is a startup error,
// never a silently-used fallback value.
var jwtSecret []byte

// requireJWTSecret reads JWT_SECRET from the environment or exits the
// process with a clear error. Called once at startup so misconfiguration is
// caught immediately instead of failing confusingly on the first login.
func requireJWTSecret() {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		log.Fatal("JWT_SECRET is not set — refusing to start (no default secret is used)")
	}
	jwtSecret = []byte(secret)
}

func createToken(user User) (string, error) {
	claims := jwt.MapClaims{
		"user_id": user.ID,
		"email":   user.Email,
		"role":    user.Role,
		"exp":     time.Now().Add(tokenLifetime).Unix(),
		"iat":     time.Now().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

// errTokenExpired is returned by parseToken specifically when the
// signature checked out but the token's exp claim has passed — kept
// distinguishable from every other parse/validation failure (bad
// signature, malformed token, wrong algorithm) so requireAuth can tell
// the caller which happened (Этап 6 security review). Both still answer
// 401 — a client can't act differently on an unauthenticated request
// either way beyond "log in again" — but a distinguishable message means
// that's not being asserted through an accidentally-shared string, and
// makes this behavior directly testable.
var errTokenExpired = fmt.Errorf("token has expired")

// parseToken validates signature and expiry and returns the user id and
// role encoded in the token's claims. Role is embedded at login rather
// than looked up fresh on every request — cheaper, and consistent with
// user_id/email already working the same way — at the cost of a role
// change only taking effect on the caller's next login (tokenLifetime is
// 8h, an acceptable tradeoff for a demo-scale app with no session
// revocation mechanism at all).
func parseToken(tokenString string) (int, string, error) {
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return jwtSecret, nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return 0, "", errTokenExpired
		}
		return 0, "", fmt.Errorf("invalid token: %w", err)
	}
	if !token.Valid {
		return 0, "", fmt.Errorf("invalid token")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return 0, "", fmt.Errorf("invalid token claims")
	}
	idFloat, ok := claims["user_id"].(float64)
	if !ok {
		return 0, "", fmt.Errorf("invalid token subject")
	}
	// role is absent from tokens issued before this claim existed — treated
	// as the zero value "", which requireRole never matches against any
	// allowed role, so such a token simply can't pass a role check (the
	// safe direction to fail in) until the holder logs in again.
	role, _ := claims["role"].(string)
	return int(idFloat), role, nil
}

// requireAuth validates the Authorization: Bearer <token> header and puts
// the authenticated user's id and role on the request context for
// downstream handlers. Responds 401 and stops the chain on any failure —
// an expired token gets its own distinguishable message from every other
// failure (Этап 6), even though the status code and the frontend's
// resulting behavior (log out, redirect to /auth — see
// auth.interceptor.ts, which only ever keys off the 401 status, never
// this message) are identical either way.
func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		authHeader := r.Header.Get("Authorization")
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" || parts[1] == "" {
			http.Error(w, "Authentication token is required", http.StatusUnauthorized)
			return
		}
		userID, role, err := parseToken(parts[1])
		if err != nil {
			if errors.Is(err, errTokenExpired) {
				http.Error(w, "Token has expired — please log in again", http.StatusUnauthorized)
				return
			}
			http.Error(w, "Invalid authentication token", http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), userIDContextKey, userID)
		ctx = context.WithValue(ctx, userRoleContextKey, role)
		next(w, r.WithContext(ctx))
	}
}

// requireRole gates a handler to callers whose token role is one of
// allowed. Must run inside requireAuth (so userRoleContextKey is already
// populated) — see the company-certifications routes in main.go/routing.go
// for how the two compose.
func requireRole(allowed ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			role, _ := r.Context().Value(userRoleContextKey).(string)
			for _, a := range allowed {
				if role == a {
					next(w, r)
					return
				}
			}
			w.Header().Set("Content-Type", "application/json")
			http.Error(w, "This action requires an auditor_qa or admin role", http.StatusForbidden)
		}
	}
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

	if user.Email == nil || strings.TrimSpace(*user.Email) == "" {
		http.Error(w, "Email is required", http.StatusBadRequest)
		return
	}
	if !checkAuthRateLimit(w, r, *user.Email) {
		return
	}
	if len(user.Password) < minPasswordLength {
		http.Error(w, fmt.Sprintf("Password must be at least %d characters", minPasswordLength), http.StatusBadRequest)
		return
	}

	created, status, errMsg := insertUser(user.Name, *user.Email, user.Password)
	if errMsg != "" {
		http.Error(w, errMsg, status)
		return
	}

	w.WriteHeader(status)
	json.NewEncoder(w).Encode(created)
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
	if !checkAuthRateLimit(w, r, credentials.Email) {
		return
	}

	var user User
	var hashedPassword string
	err := db.QueryRow(
		"SELECT id, name, email, password, role FROM users WHERE email=$1",
		credentials.Email,
	).Scan(&user.ID, &user.Name, &user.Email, &hashedPassword, &user.Role)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Invalid email or password", http.StatusUnauthorized)
			return
		}
		serverError(w, "loginUser query", err)
		return
	}

	if !checkPasswordHash(credentials.Password, hashedPassword) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	user.Password = ""
	token, err := createToken(user)
	if err != nil {
		serverError(w, "loginUser createToken", err)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"message": "Login successful",
		"token":   token,
		"user":    user,
	})
}

// meHandler returns the currently authenticated user, resolved from the
// token validated by requireAuth. The frontend needs this to restore a
// session after a page reload without re-sending credentials.
func meHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, _ := r.Context().Value(userIDContextKey).(int)

	var user User
	err := db.QueryRow("SELECT id, name, email, role FROM users WHERE id=$1", userID).Scan(&user.ID, &user.Name, &user.Email, &user.Role)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "User no longer exists", http.StatusUnauthorized)
			return
		}
		serverError(w, "meHandler query", err)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"user": user})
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
		serverError(w, "getUsers query", err)
		return
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email); err != nil {
			serverError(w, "getUsers scan", err)
			return
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "getUsers rows", err)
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

	if u.Email == nil || strings.TrimSpace(*u.Email) == "" {
		http.Error(w, "Email is required", http.StatusBadRequest)
		return
	}
	if len(u.Password) < minPasswordLength {
		http.Error(w, fmt.Sprintf("Password must be at least %d characters", minPasswordLength), http.StatusBadRequest)
		return
	}

	created, status, errMsg := insertUser(u.Name, *u.Email, u.Password)
	if errMsg != "" {
		http.Error(w, errMsg, status)
		return
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(created)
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

	var args []any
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
		serverError(w, "updateUser exec", err)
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
		serverError(w, "deleteUser exec", err)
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

// enableCORS restricts cross-origin requests to the Angular dev server
// (configurable via CORS_ORIGIN, e.g. for a future production frontend
// origin) instead of the previous wildcard "*", and allows the
// Authorization header so the frontend can send its bearer token.
func enableCORS(next http.Handler) http.Handler {
	allowedOrigin := getEnv("CORS_ORIGIN", "http://localhost:4200")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ── main ──────────────────────────────────────────────────────────────────────

func main() {
	// Optional — fine if .env doesn't exist (e.g. env vars set another way).
	_ = godotenv.Load()

	requireJWTSecret()
	initDB()
	defer db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/", serveUI)
	// authentication endpoints — registration and login stay public,
	// everything that reads or changes user data now requires a valid token.
	mux.HandleFunc("/api/register", registerUser)
	mux.HandleFunc("/api/login", loginUser)
	mux.HandleFunc("/api/me", requireAuth(meHandler))

	// user management (CRUD) — previously reachable by anyone with no
	// token at all; now behind requireAuth.
	mux.HandleFunc("/api/users", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getUsers(w, r)
			return
		}
		if r.Method == http.MethodPost {
			createUser(w, r)
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}))
	mux.HandleFunc("/api/users/", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		// trailing slash route: includes id
		switch r.Method {
		case http.MethodPut:
			updateUser(w, r)
		case http.MethodDelete:
			deleteUser(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}))

	// Compliance/certification catalog — companies, certification_types,
	// products and company_certifications have no owner column (see
	// migrations/0002-0006). Reading is open to any authenticated user;
	// writing (create/update/delete) is restricted to auditor_qa/admin
	// (Этап 1, feature/ui-fixes-and-route-estimate follow-up) — an
	// ordinary user could otherwise edit another company's certification
	// catalog entry and silently change everyone's compliance-risk result.
	// See requireRole and users.role (migration 0020).
	mux.HandleFunc("/api/companies", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:  listCompanies,
		http.MethodPost: requireRole("auditor_qa", "admin")(createCompany),
	})))
	mux.HandleFunc("/api/companies/", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:    getCompany,
		http.MethodPut:    requireRole("auditor_qa", "admin")(updateCompany),
		http.MethodDelete: requireRole("auditor_qa", "admin")(deleteCompany),
	})))

	mux.HandleFunc("/api/certification-types", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:  listCertificationTypes,
		http.MethodPost: requireRole("auditor_qa", "admin")(createCertificationType),
	})))
	mux.HandleFunc("/api/certification-types/", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:    getCertificationType,
		http.MethodPut:    requireRole("auditor_qa", "admin")(updateCertificationType),
		http.MethodDelete: requireRole("auditor_qa", "admin")(deleteCertificationType),
	})))

	mux.HandleFunc("/api/products", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:  listProducts,
		http.MethodPost: requireRole("auditor_qa", "admin")(createProduct),
	})))
	mux.HandleFunc("/api/products/", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:    getProduct,
		http.MethodPut:    requireRole("auditor_qa", "admin")(updateProduct),
		http.MethodDelete: requireRole("auditor_qa", "admin")(deleteProduct),
	})))

	// company_certifications: creating, editing, deleting, or verifying a
	// certification record requires the auditor_qa or admin role
	// (feature/ui-fixes-and-route-estimate, Task 4 hardening) — see
	// requireRole and compliance/engine.go's document+verification gate.
	// Reading stays open to any authenticated user, same as the rest of
	// the catalog.
	mux.HandleFunc("/api/company-certifications", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:  listCompanyCertifications,
		http.MethodPost: requireRole("auditor_qa", "admin")(createCompanyCertification),
	})))
	// Trailing-slash route dispatches on path shape first: "/{id}" (plain
	// CRUD) vs "/{id}/document" (file download) need telling apart before
	// method dispatch can happen — see dispatchCompanyCertificationSubroute.
	mux.HandleFunc("/api/company-certifications/", requireAuth(dispatchCompanyCertificationSubroute))

	// Lanes — owner-scoped (see lanes.go). /api/lanes/{id}/stops,
	// /api/lanes/{id}/stops/{stopId} and /api/lanes/{id}/risk-assessment
	// all share the "/api/lanes/" prefix, so the trailing-slash route
	// dispatches on path shape first, then method.
	mux.HandleFunc("/api/lanes", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet:  listLanes,
		http.MethodPost: createLane,
	})))
	mux.HandleFunc("/api/lanes/", requireAuth(dispatchLaneSubroute))

	// What's expiring across the caller's own lanes in the next N days
	// (Этап 4, expiring.go) — owner-scoped the same way lanes are; days
	// defaults to 30, validated 1-365.
	mux.HandleFunc("/api/expiring", requireAuth(dispatchByMethod(map[string]http.HandlerFunc{
		http.MethodGet: getExpiringCertifications,
	})))

	// Frozen assessment snapshots (Этап 2, lane_assessments.go). A
	// snapshot is its own top-level resource once created — fetched by
	// its own id, not nested under the lane it came from — but ownership
	// is still resolved by joining through the lane (getLaneAssessment).
	// "/{id}/export" (Этап 5) needs path-shape dispatch, same pattern as
	// every other nested resource in this file.
	mux.HandleFunc("/api/assessments/", requireAuth(dispatchAssessmentSubroute))

	port := getEnv("PORT", "8080")
	log.Println("Auth server running on http://localhost:" + port)
	log.Fatal(http.ListenAndServe(":"+port, enableCORS(mux)))
}
