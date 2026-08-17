package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testDB opens a connection using the same env-var convention as initDB
// (buildConnStr), but skips the test instead of calling log.Fatal when
// Postgres isn't reachable — this package has no DB-integration test
// harness today, and a hard failure here would take down the other,
// DB-free tests in this package along with it. This is the one test in
// the suite that genuinely needs a real database: proving a snapshot
// stays frozen after the underlying data changes is an end-to-end
// persistence behavior, not something a pure function test can exercise.
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := sql.Open("postgres", buildConnStr())
	if err != nil {
		t.Skipf("could not open database connection, skipping: %v", err)
	}
	if err := conn.Ping(); err != nil {
		t.Skipf("Postgres not reachable, skipping integration test: %v", err)
	}
	return conn
}

// TestLaneAssessment_FrozenAfterUnderlyingDataChanges is the test the
// feature exists to satisfy: once a snapshot is taken, editing the
// certification record it was based on must NOT change what the snapshot
// reports later. Builds its own minimal fixture (a lane with one stop and
// one product requirement, deliberately starting with NO
// company_certifications row at all, i.e. status "unknown"), takes a
// snapshot via the real HTTP handler, then inserts a company_certifications
// row that would flip the live status to "not_held", and asserts the
// snapshot re-fetched via GET /api/assessments/{id} still says "unknown".
func TestLaneAssessment_FrozenAfterUnderlyingDataChanges(t *testing.T) {
	conn := testDB(t)
	// Registered before the row-cleanup below so it runs AFTER it —
	// t.Cleanup runs last-registered-first, and closing the connection
	// before the row-cleanup callback runs would make every DELETE in it
	// fail silently (Exec's error return is intentionally ignored there,
	// since cleanup failures shouldn't fail the test) and leak fixture
	// rows into the dev database on every failed run. Learned this the
	// hard way: a plain `defer conn.Close()` here caused exactly that.
	t.Cleanup(func() { conn.Close() })
	db = conn

	var userID, companyID, certTypeID, productID, laneID int

	mustExec := func(query string, args ...any) sql.Result {
		t.Helper()
		res, err := conn.Exec(query, args...)
		if err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return res
	}
	mustScanID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return id
	}

	userID = mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"lane-assessment-test", "lane-assessment-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	companyID = mustScanID(
		"INSERT INTO companies (name, country, role) VALUES ($1, 'XX', 'manufacturer') RETURNING id",
		"Snapshot Test Co",
	)
	certTypeID = mustScanID(
		"INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Snapshot Test Cert', 'Test Body') RETURNING id",
		"SNAPTEST",
	)
	productID = mustScanID(
		"INSERT INTO products (name) VALUES ($1) RETURNING id",
		"Snapshot Test Product",
	)
	mustExec(
		"INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode) VALUES ($1, $2, 'stop', '')",
		productID, certTypeID,
	)
	laneID = mustScanID(
		"INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id",
		userID, productID,
	)
	mustExec(
		"INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival) VALUES ($1, 1, $2, '2027-01-05')",
		laneID, companyID,
	)

	t.Cleanup(func() {
		// Reverse FK order. Best-effort — this is dev-database cleanup,
		// not something the test's pass/fail should hinge on.
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lane_stops WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID)
		conn.Exec("DELETE FROM company_certifications WHERE company_id=$1", companyID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", certTypeID)
		conn.Exec("DELETE FROM companies WHERE id=$1", companyID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	ctx := context.WithValue(context.Background(), userIDContextKey, userID)

	// Step 1: no company_certifications row exists yet -> the live status
	// for this stop/requirement is "unknown". Take a snapshot.
	createReq := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), nil).WithContext(ctx)
	createRec := httptest.NewRecorder()
	createLaneAssessment(createRec, createReq)

	if createRec.Code != http.StatusCreated {
		t.Fatalf("createLaneAssessment status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	var created LaneAssessmentSummary
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("could not decode createLaneAssessment response: %v", err)
	}
	if created.OverallStatus != "unknown" {
		t.Fatalf("overall_status = %q, want %q (no company_certifications row exists yet)", created.OverallStatus, "unknown")
	}

	// Step 2: change the underlying data — explicitly confirm the company
	// does NOT hold the certification. This is a real, visible status
	// change for a FRESH assessment (unknown -> not_held).
	mustExec(
		"INSERT INTO company_certifications (company_id, certification_type_id, status, evidence_source, recorded_by) VALUES ($1, $2, 'not_held', 'test mutation', $3)",
		companyID, certTypeID, userID,
	)

	// Sanity check: a NEW live assessment must reflect the change — this
	// is what proves the mutation actually did something, so the frozen-
	// snapshot assertion below isn't vacuous.
	liveResp, err := computeLaneRiskAssessment(laneID, userID, defaultExpiringSoonWindowDays)
	if err != nil {
		t.Fatalf("computeLaneRiskAssessment after mutation: %v", err)
	}
	if len(liveResp.Cells) != 1 || liveResp.Cells[0].Status != "not_held" {
		t.Fatalf("live assessment after mutation = %+v, want a single cell with status not_held", liveResp.Cells)
	}

	// Step 3: re-fetch the ORIGINAL snapshot. It must still say "unknown"
	// — this is the actual point of the feature.
	getReq := httptest.NewRequest(http.MethodGet, pathForAssessment(created.ID), nil).WithContext(ctx)
	getRec := httptest.NewRecorder()
	getLaneAssessment(getRec, getReq)

	if getRec.Code != http.StatusOK {
		t.Fatalf("getLaneAssessment status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	var fetched LaneAssessmentDetail
	if err := json.Unmarshal(getRec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("could not decode getLaneAssessment response: %v", err)
	}
	if fetched.OverallStatus != "unknown" {
		t.Errorf("re-fetched snapshot overall_status = %q, want %q (must not reflect the later mutation)", fetched.OverallStatus, "unknown")
	}
	if strings.Contains(string(fetched.Payload), `"status":"not_held"`) {
		t.Error("re-fetched snapshot payload contains the post-mutation status \"not_held\" — the snapshot changed after the fact")
	}
	if !strings.Contains(string(fetched.Payload), `"status":"unknown"`) {
		t.Error("re-fetched snapshot payload lost its original \"unknown\" status")
	}
}

func pathForLaneAssessments(laneID int) string {
	return "/api/lanes/" + strconv.Itoa(laneID) + "/assessments"
}

func pathForAssessment(id int) string {
	return "/api/assessments/" + strconv.Itoa(id)
}
