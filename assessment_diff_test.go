package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGetLaneAssessmentDiff_DetectsStatusChange(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(query, args...); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
	}
	mustScanID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return id
	}

	userID := mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"diff-test", "diff-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	companyID := mustScanID("INSERT INTO companies (name, country, role) VALUES ($1, 'XX', 'manufacturer') RETURNING id", "Diff Test Co")
	certTypeID := mustScanID("INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Diff Test Cert', 'Test Body') RETURNING id", "DIFFTEST")
	productID := mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Diff Test Product")
	mustExec("INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode) VALUES ($1, $2, 'stop', '')", productID, certTypeID)
	laneID := mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", userID, productID)
	mustExec("INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival) VALUES ($1, 1, $2, '2027-01-05')", laneID, companyID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lane_stops WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM company_certifications WHERE company_id=$1", companyID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", certTypeID)
		conn.Exec("DELETE FROM companies WHERE id=$1", companyID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	ctx := context.WithValue(context.Background(), userIDContextKey, userID)

	createSnapshot := func() LaneAssessmentSummary {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), nil).WithContext(ctx)
		rec := httptest.NewRecorder()
		createLaneAssessment(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("createLaneAssessment status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var s LaneAssessmentSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return s
	}

	// Snapshot 1: no company_certifications row at all -> "unknown".
	first := createSnapshot()
	if first.OverallStatus != "unknown" {
		t.Fatalf("first snapshot overall_status = %q, want unknown", first.OverallStatus)
	}

	// Change the underlying record -> confirmed not_held.
	mustExec(
		"INSERT INTO company_certifications (company_id, certification_type_id, status, evidence_source) VALUES ($1, $2, 'not_held', 'test fixture')",
		companyID, certTypeID,
	)
	second := createSnapshot()
	if second.OverallStatus != "not_held" {
		t.Fatalf("second snapshot overall_status = %q, want not_held", second.OverallStatus)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/assessments/"+strconv.Itoa(second.ID)+"/diff?against="+strconv.Itoa(first.ID), nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	getLaneAssessmentDiff(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("getLaneAssessmentDiff status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var diff assessmentDiffResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &diff); err != nil {
		t.Fatalf("decode diff response: %v", err)
	}
	if diff.FromAssessmentID != first.ID || diff.ToAssessmentID != second.ID {
		t.Errorf("from/to = %d/%d, want %d/%d (chronological order regardless of URL/query order)", diff.FromAssessmentID, diff.ToAssessmentID, first.ID, second.ID)
	}
	if len(diff.Entries) != 1 {
		t.Fatalf("len(entries) = %d, want 1: %+v", len(diff.Entries), diff.Entries)
	}
	entry := diff.Entries[0]
	if entry.Before == nil || entry.Before.Status != "unknown" {
		t.Errorf("entry.Before = %+v, want status unknown", entry.Before)
	}
	if entry.After == nil || entry.After.Status != "not_held" {
		t.Errorf("entry.After = %+v, want status not_held", entry.After)
	}
	found := false
	for _, c := range entry.Changed {
		if c == "status" {
			found = true
		}
	}
	if !found {
		t.Errorf("entry.Changed = %v, want it to include %q", entry.Changed, "status")
	}
}

func TestGetLaneAssessmentDiff_IdenticalSnapshots_NoEntries(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	mustScanID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return id
	}

	userID := mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"diff-identical-test", "diff-identical-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	productID := mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Diff Identical Test Product")
	laneID := mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", userID, productID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	ctx := context.WithValue(context.Background(), userIDContextKey, userID)
	createSnapshot := func() LaneAssessmentSummary {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), nil).WithContext(ctx)
		rec := httptest.NewRecorder()
		createLaneAssessment(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("createLaneAssessment status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var s LaneAssessmentSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return s
	}

	// No product_requirements at all for this product -> no_requirements,
	// zero cells both times, nothing to diff.
	first := createSnapshot()
	second := createSnapshot()

	req := httptest.NewRequest(http.MethodGet, "/api/assessments/"+strconv.Itoa(second.ID)+"/diff?against="+strconv.Itoa(first.ID), nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	getLaneAssessmentDiff(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("getLaneAssessmentDiff status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var diff assessmentDiffResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &diff); err != nil {
		t.Fatalf("decode diff response: %v", err)
	}
	if len(diff.Entries) != 0 {
		t.Errorf("len(entries) = %d, want 0 (both snapshots are of an unchanged, requirement-free lane): %+v", len(diff.Entries), diff.Entries)
	}
	if diff.RulesVersionMismatch {
		t.Error("rules_version_mismatch = true, want false (both snapshots taken under the current code)")
	}
}

// A snapshot on a lane owned by a different user must not be diffable —
// same "don't reveal existence" 404 rule as getLaneAssessment.
func TestGetLaneAssessmentDiff_NotOwner_404(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	mustScanID := func(query string, args ...any) int {
		t.Helper()
		var id int
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("fixture setup failed (%q): %v", query, err)
		}
		return id
	}

	ownerID := mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"diff-owner-test", "diff-owner-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	otherID := mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"diff-other-test", "diff-other-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	productID := mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Diff Owner Test Product")
	laneID := mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", ownerID, productID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM users WHERE id=$1", ownerID)
		conn.Exec("DELETE FROM users WHERE id=$1", otherID)
	})

	ownerCtx := context.WithValue(context.Background(), userIDContextKey, ownerID)
	req := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), nil).WithContext(ownerCtx)
	rec := httptest.NewRecorder()
	createLaneAssessment(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLaneAssessment status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var s LaneAssessmentSummary
	json.Unmarshal(rec.Body.Bytes(), &s)

	otherCtx := context.WithValue(context.Background(), userIDContextKey, otherID)
	diffReq := httptest.NewRequest(http.MethodGet, "/api/assessments/"+strconv.Itoa(s.ID)+"/diff?against="+strconv.Itoa(s.ID), nil).WithContext(otherCtx)
	diffRec := httptest.NewRecorder()
	getLaneAssessmentDiff(diffRec, diffReq)
	if diffRec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (not the owner)", diffRec.Code)
	}
	if strings.Contains(strings.ToLower(diffRec.Body.String()), "forbidden") {
		t.Errorf("body reveals existence via a 403-style message instead of a plain 404: %s", diffRec.Body.String())
	}
}
