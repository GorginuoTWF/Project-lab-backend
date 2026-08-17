package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// requireRole is the sole gate standing between "any logged-in user" and
// "only auditor_qa/admin" for company_certifications writes (feature/
// ui-fixes-and-route-estimate, Task 4). It needs a direct test since a
// mistake here (e.g. an inverted condition) would silently reopen the
// exact hole this hardening exists to close.
func TestRequireRole(t *testing.T) {
	cases := []struct {
		name       string
		role       string
		wantCalled bool
		wantStatus int
	}{
		{"admin role passes", "admin", true, http.StatusOK},
		{"auditor_qa role passes", "auditor_qa", true, http.StatusOK},
		{"plain user role is rejected", "user", false, http.StatusForbidden},
		{"empty role (e.g. a pre-Task-4 token) is rejected", "", false, http.StatusForbidden},
		{"unrelated role string is rejected", "admin ", false, http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			handler := requireRole("auditor_qa", "admin")(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			})

			req := httptest.NewRequest(http.MethodPost, "/whatever", nil)
			ctx := context.WithValue(req.Context(), userRoleContextKey, tc.role)
			req = req.WithContext(ctx)
			rec := httptest.NewRecorder()

			handler(rec, req)

			if called != tc.wantCalled {
				t.Errorf("wrapped handler called = %v, want %v", called, tc.wantCalled)
			}
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

// A missing role in context (never happened via requireAuth at all) must
// fail the same way an empty string does — not panic, not pass through.
func TestRequireRole_NoRoleInContext(t *testing.T) {
	called := false
	handler := requireRole("auditor_qa", "admin")(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})

	req := httptest.NewRequest(http.MethodPost, "/whatever", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if called {
		t.Error("wrapped handler should not have been called with no role in context")
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

// setTestJWTSecret points the package-level jwtSecret at a throwaway
// value for the duration of one test, restoring whatever was there
// before on cleanup — parseToken/createToken read the package var
// directly rather than taking it as a parameter, so tests have to set it
// the same way requireJWTSecret does at real startup.
func setTestJWTSecret(t *testing.T) {
	t.Helper()
	previous := jwtSecret
	jwtSecret = []byte("test-secret-do-not-use-in-production")
	t.Cleanup(func() { jwtSecret = previous })
}

// TestParseToken_DistinguishesExpiredFromInvalid is the Этап 6 security-
// review requirement made concrete: an expired token and a garbage/wrong-
// signature token must fail differently, not collapse into the same
// generic error the way they did before this review.
func TestParseToken_DistinguishesExpiredFromInvalid(t *testing.T) {
	setTestJWTSecret(t)

	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		signed, err := token.SignedString(jwtSecret)
		if err != nil {
			t.Fatalf("could not sign test token: %v", err)
		}
		return signed
	}

	t.Run("expired token: errors.Is(err, errTokenExpired) is true", func(t *testing.T) {
		expired := sign(jwt.MapClaims{
			"user_id": float64(1),
			"role":    "user",
			"exp":     time.Now().Add(-1 * time.Hour).Unix(),
			"iat":     time.Now().Add(-2 * time.Hour).Unix(),
		})
		_, _, err := parseToken(expired)
		if !errors.Is(err, errTokenExpired) {
			t.Errorf("err = %v, want errors.Is(err, errTokenExpired) to be true", err)
		}
	})

	t.Run("malformed token: not reported as expired", func(t *testing.T) {
		_, _, err := parseToken("this-is-not-a-jwt-at-all")
		if err == nil {
			t.Fatal("expected an error for a malformed token")
		}
		if errors.Is(err, errTokenExpired) {
			t.Error("a malformed token must not be reported as expired")
		}
	})

	t.Run("wrong signing secret: not reported as expired", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"user_id": float64(1),
			"exp":     time.Now().Add(1 * time.Hour).Unix(),
		})
		signedWithWrongSecret, err := token.SignedString([]byte("a-totally-different-secret"))
		if err != nil {
			t.Fatalf("could not sign test token: %v", err)
		}
		_, _, err = parseToken(signedWithWrongSecret)
		if err == nil {
			t.Fatal("expected an error for a bad-signature token")
		}
		if errors.Is(err, errTokenExpired) {
			t.Error("a bad-signature token must not be reported as expired")
		}
	})

	t.Run("valid, unexpired token parses successfully", func(t *testing.T) {
		valid := sign(jwt.MapClaims{
			"user_id": float64(42),
			"role":    "admin",
			"exp":     time.Now().Add(1 * time.Hour).Unix(),
			"iat":     time.Now().Unix(),
		})
		userID, role, err := parseToken(valid)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if userID != 42 || role != "admin" {
			t.Errorf("got (%d, %q), want (42, \"admin\")", userID, role)
		}
	})
}

// TestRequireAuth_ExpiredVsInvalidHaveDistinguishable401Bodies proves the
// distinction survives all the way to the HTTP response, not just inside
// parseToken — and that both cases still answer 401 (the frontend's
// auth.interceptor.ts only ever keys off the status code, never this
// message, so this change doesn't alter its logout-on-401 behavior).
func TestRequireAuth_ExpiredVsInvalidHaveDistinguishable401Bodies(t *testing.T) {
	setTestJWTSecret(t)
	handler := requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		signed, err := token.SignedString(jwtSecret)
		if err != nil {
			t.Fatalf("could not sign test token: %v", err)
		}
		return signed
	}

	doRequest := func(bearerValue string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, "/whatever", nil)
		req.Header.Set("Authorization", "Bearer "+bearerValue)
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec.Code, rec.Body.String()
	}

	expiredToken := sign(jwt.MapClaims{"user_id": float64(1), "exp": time.Now().Add(-1 * time.Hour).Unix()})
	expiredStatus, expiredBody := doRequest(expiredToken)

	invalidStatus, invalidBody := doRequest("garbage-not-a-jwt")

	if expiredStatus != http.StatusUnauthorized {
		t.Errorf("expired token status = %d, want 401", expiredStatus)
	}
	if invalidStatus != http.StatusUnauthorized {
		t.Errorf("invalid token status = %d, want 401", invalidStatus)
	}
	if expiredBody == invalidBody {
		t.Errorf("expired-token and invalid-token 401 response bodies must be distinguishable; both were %q", expiredBody)
	}
}
