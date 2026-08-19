package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// expiringFixture builds one company + one certification type + one owned
// lane/stop, so getExpiringCertifications has something real and isolated
// to evaluate — same pattern as remediation_test.go's fixture.
type expiringFixture struct {
	t                 *testing.T
	userID, companyID int
	certTypeID        int
	productID, laneID int
}

func newExpiringFixture(t *testing.T) *expiringFixture {
	t.Helper()
	conn := testDB(t)
	db = conn

	mustScanID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return id
	}
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(query, args...); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
	}

	f := &expiringFixture{t: t}
	f.userID = mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"expiring-test", "expiring-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	f.companyID = mustScanID("INSERT INTO companies (name, country, role) VALUES ($1, 'XX', 'manufacturer') RETURNING id", "Expiring Test Co")
	f.certTypeID = mustScanID("INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Expiring Test Cert', 'Test Body') RETURNING id", "EXPTEST")
	f.productID = mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Expiring Test Product")
	mustExec("INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode) VALUES ($1, $2, 'stop', '')", f.productID, f.certTypeID)
	f.laneID = mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", f.userID, f.productID)
	mustExec("INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival) VALUES ($1, 1, $2, '2027-01-05')", f.laneID, f.companyID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", f.laneID)
		conn.Exec("DELETE FROM lane_stops WHERE lane_id=$1", f.laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", f.laneID)
		conn.Exec("DELETE FROM product_requirements WHERE product_id=$1", f.productID)
		conn.Exec("DELETE FROM company_certifications WHERE company_id=$1", f.companyID)
		conn.Exec("DELETE FROM products WHERE id=$1", f.productID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", f.certTypeID)
		conn.Exec("DELETE FROM companies WHERE id=$1", f.companyID)
		conn.Exec("DELETE FROM users WHERE id=$1", f.userID)
		conn.Close()
	})

	return f
}

func (f *expiringFixture) heldValidWithDocument(expiresAt string) {
	f.t.Helper()
	if _, err := db.Exec(
		`INSERT INTO company_certifications
		   (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source,
		    document_path, document_mime_type, document_size_bytes, document_sha256, document_uploaded_by, document_uploaded_at,
		    verified_by, verified_at)
		 VALUES ($1, $2, 'held', '2020-01-01', $3, 'EXP-001', 'test fixture',
		         'demo-evidence/gdp-alpha-valid.pdf', 'application/pdf', 100, 'deadbeef', $4, now(), $4, now())`,
		f.companyID, f.certTypeID, expiresAt, f.userID,
	); err != nil {
		f.t.Fatalf("heldValidWithDocument: %v", err)
	}
}

func fetchExpiring(t *testing.T, userID, days int) expiringResponse {
	t.Helper()
	ctx := context.WithValue(context.Background(), userIDContextKey, userID)
	req := httptest.NewRequest(http.MethodGet, "/api/expiring?days="+strconv.Itoa(days), nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	getExpiringCertifications(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("getExpiringCertifications status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp expiringResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp
}

func TestGetExpiringCertifications_AlreadyExpired_GoesInExpiredNotExpiringSoon(t *testing.T) {
	f := newExpiringFixture(t)
	f.heldValidWithDocument("2020-06-01") // long past

	resp := fetchExpiring(t, f.userID, 30)

	foundExpired := false
	for _, e := range resp.Expired {
		if e.CompanyID == f.companyID {
			foundExpired = true
		}
	}
	for _, e := range resp.ExpiringSoon {
		if e.CompanyID == f.companyID {
			t.Errorf("company appeared in expiring_soon, want only in expired: %+v", e)
		}
	}
	if !foundExpired {
		t.Errorf("company not found in expired: %+v", resp.Expired)
	}
}

func TestGetExpiringCertifications_ExpiringSoon_HasAffectedLaneID(t *testing.T) {
	f := newExpiringFixture(t)
	f.heldValidWithDocument(time.Now().AddDate(0, 0, 10).Format("2006-01-02")) // within the 30-day window

	resp := fetchExpiring(t, f.userID, 30)

	found := false
	for _, e := range resp.ExpiringSoon {
		if e.CompanyID == f.companyID {
			found = true
			hasLane := false
			for _, id := range e.AffectedLaneIDs {
				if id == f.laneID {
					hasLane = true
				}
			}
			if !hasLane {
				t.Errorf("affected_lane_ids = %v, want it to include lane %d", e.AffectedLaneIDs, f.laneID)
			}
		}
	}
	if !found {
		t.Errorf("company not found in expiring_soon: %+v", resp.ExpiringSoon)
	}
}

// Round 4, Блок 2: Status/HasDocument were added to the wire shape so the
// merged certificate-directory page can render a status column and a
// document-presence column without needing two arrays plus positional
// bucket knowledge.
func TestGetExpiringCertifications_EntryCarriesStatusAndHasDocument(t *testing.T) {
	f := newExpiringFixture(t)
	f.heldValidWithDocument(time.Now().AddDate(0, 0, 10).Format("2006-01-02")) // within the 30-day window

	resp := fetchExpiring(t, f.userID, 30)

	found := false
	for _, e := range resp.ExpiringSoon {
		if e.CompanyID == f.companyID {
			found = true
			if e.Status != "expiring_soon" {
				t.Errorf("Status = %q, want %q", e.Status, "expiring_soon")
			}
			if !e.HasDocument {
				t.Errorf("HasDocument = false, want true (fixture attaches a document)")
			}
		}
	}
	if !found {
		t.Errorf("company not found in expiring_soon: %+v", resp.ExpiringSoon)
	}
}

func TestGetExpiringCertifications_UnknownOrNotHeld_CapturesRealGap(t *testing.T) {
	f := newExpiringFixture(t)
	// No company_certifications row at all -> unknown, on this fixture's own lane.

	resp := fetchExpiring(t, f.userID, 30)

	found := false
	for _, e := range resp.UnknownOrNotHeld {
		if e.LaneID == f.laneID && e.Status == "unknown" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected an unknown entry for lane %d, got: %+v", f.laneID, resp.UnknownOrNotHeld)
	}
}

// A different user's lane must never leak into the caller's own list —
// same ownership boundary as every other lane-derived resource.
func TestGetExpiringCertifications_OtherUsersLane_NotIncluded(t *testing.T) {
	f := newExpiringFixture(t)
	f.heldValidWithDocument(time.Now().AddDate(0, 0, 5).Format("2006-01-02"))

	otherUserID := int(0)
	if err := db.QueryRow(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"expiring-other-test", "expiring-other-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	).Scan(&otherUserID); err != nil {
		t.Fatalf("create other user: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id=$1", otherUserID) })

	resp := fetchExpiring(t, otherUserID, 30)
	for _, e := range resp.ExpiringSoon {
		if e.CompanyID == f.companyID {
			t.Errorf("another user's expiring list included a company only reachable via this fixture's own lane: %+v", e)
		}
	}
	for _, e := range resp.UnknownOrNotHeld {
		if e.LaneID == f.laneID {
			t.Errorf("another user's unknown_or_not_held list included this fixture's own lane: %+v", e)
		}
	}
}
