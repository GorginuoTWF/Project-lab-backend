package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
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
