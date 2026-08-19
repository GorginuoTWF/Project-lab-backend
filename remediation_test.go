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

// remediationFixture builds an isolated (company, certification_type) pair
// for one test — same pattern as lane_assessments_test.go's testDB/mustExec
// helpers, so remediation tests don't depend on the seeded demo dataset
// (whose exact cities/statuses could drift as other migrations are added).
type remediationFixture struct {
	t          *testing.T
	conn       *sql.DB
	certTypeID int
	userID     int
	companyIDs []int
}

func newRemediationFixture(t *testing.T) *remediationFixture {
	t.Helper()
	conn := testDB(t)
	f := &remediationFixture{t: t, conn: conn}

	f.certTypeID = f.mustScanID(
		"INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Remediation Test Cert', 'Test Body') RETURNING id",
		"REMEDTEST-"+time.Now().Format("150405.000000000"),
	)
	f.userID = f.mustScanID(
		"INSERT INTO users (name, email, password) VALUES ('Remediation Test', $1, 'x') RETURNING id",
		"remediation-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)

	t.Cleanup(func() {
		for _, id := range f.companyIDs {
			conn.Exec("DELETE FROM company_certifications WHERE company_id=$1", id)
			conn.Exec("DELETE FROM companies WHERE id=$1", id)
		}
		conn.Exec("DELETE FROM certification_types WHERE id=$1", f.certTypeID)
		conn.Exec("DELETE FROM users WHERE id=$1", f.userID)
		conn.Close()
	})

	return f
}

func (f *remediationFixture) mustScanID(query string, args ...any) int {
	f.t.Helper()
	var id int
	if err := f.conn.QueryRow(query, args...).Scan(&id); err != nil {
		f.t.Fatalf("fixture setup failed (%q): %v", query, err)
	}
	return id
}

func (f *remediationFixture) mustExec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.conn.Exec(query, args...); err != nil {
		f.t.Fatalf("fixture setup failed (%q): %v", query, err)
	}
}

// newCompany creates a company with the given city/storage_type (storageType
// may be "" for "not set") and tracks it for cleanup.
func (f *remediationFixture) newCompany(name, city, storageType string) int {
	f.t.Helper()
	var id int
	var err error
	if storageType == "" {
		err = f.conn.QueryRow(
			"INSERT INTO companies (name, country, city, role) VALUES ($1, 'XX', $2, 'warehouse') RETURNING id",
			name, city,
		).Scan(&id)
	} else {
		err = f.conn.QueryRow(
			"INSERT INTO companies (name, country, city, role, storage_type) VALUES ($1, 'XX', $2, 'warehouse', $3) RETURNING id",
			name, city, storageType,
		).Scan(&id)
	}
	if err != nil {
		f.t.Fatalf("newCompany %q: %v", name, err)
	}
	f.companyIDs = append(f.companyIDs, id)
	return id
}

func (f *remediationFixture) heldValidWithDocument(companyID int, expiresAt string) {
	f.mustExec(
		`INSERT INTO company_certifications
		   (company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source,
		    document_path, document_mime_type, document_size_bytes, document_sha256, document_uploaded_by, document_uploaded_at,
		    verified_by, verified_at)
		 VALUES ($1, $2, 'held', '2025-01-01', $3, 'REMED-001', 'test fixture',
		         'demo-evidence/gdp-alpha-valid.pdf', 'application/pdf', 100, 'deadbeef', $4, now(),
		         $4, now())`,
		companyID, f.certTypeID, expiresAt, f.userID,
	)
}

func (f *remediationFixture) notHeld(companyID int) {
	f.mustExec(
		"INSERT INTO company_certifications (company_id, certification_type_id, status, evidence_source) VALUES ($1, $2, 'not_held', 'test fixture')",
		companyID, f.certTypeID,
	)
}

var testAssessAgainst = time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)
var testExpiringSoonWindow = 30 * 24 * time.Hour

func TestFindRemediationCandidates_SameCityValidWithDocument_ReturnsCandidate(t *testing.T) {
	f := newRemediationFixture(t)
	blocked := f.newCompany("Blocked Co", "Brussels", "bonded_warehouse")
	f.notHeld(blocked)
	candidate := f.newCompany("Candidate Co", "Brussels", "cold_chain_2_8")
	f.heldValidWithDocument(candidate, "2028-01-01")

	got, err := findRemediationCandidates(f.conn, blocked, f.certTypeID, testAssessAgainst, testExpiringSoonWindow)
	if err != nil {
		t.Fatalf("findRemediationCandidates: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1: %+v", len(got), got)
	}
	if got[0].CompanyID != candidate {
		t.Errorf("candidate id = %d, want %d", got[0].CompanyID, candidate)
	}
	if got[0].RankTier != "valid_with_document" {
		t.Errorf("rank tier = %q, want valid_with_document", got[0].RankTier)
	}
	if got[0].StorageType == nil || *got[0].StorageType != "cold_chain_2_8" {
		t.Errorf("storage_type = %v, want cold_chain_2_8 (informational, not filtered)", got[0].StorageType)
	}
}

// Item 4 (Blok 1): no candidates is a real, honest RESULT — an empty slice,
// never nil, so the caller can render "no candidates in the directory"
// instead of silently rendering nothing (see risk_assessment.go's own
// comment on why omitempty was deliberately removed from this field).
func TestFindRemediationCandidates_NoOtherCompanyInCity_ReturnsEmptyNotNil(t *testing.T) {
	f := newRemediationFixture(t)
	blocked := f.newCompany("Lonely Co", "Nowhereville", "ambient")
	f.notHeld(blocked)

	got, err := findRemediationCandidates(f.conn, blocked, f.certTypeID, testAssessAgainst, testExpiringSoonWindow)
	if err != nil {
		t.Fatalf("findRemediationCandidates: %v", err)
	}
	if got == nil {
		t.Fatal("got nil, want a non-nil empty slice")
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0: %+v", len(got), got)
	}
}

// A candidate whose certificate has already expired (relative to
// assessAgainst) is not a real fix and must not appear.
func TestFindRemediationCandidates_ExpiredCandidate_Excluded(t *testing.T) {
	f := newRemediationFixture(t)
	blocked := f.newCompany("Blocked Co", "Vienna", "ambient")
	f.notHeld(blocked)
	expiredCandidate := f.newCompany("Expired Candidate Co", "Vienna", "ambient")
	f.heldValidWithDocument(expiredCandidate, "2020-01-01") // long before testAssessAgainst

	got, err := findRemediationCandidates(f.conn, blocked, f.certTypeID, testAssessAgainst, testExpiringSoonWindow)
	if err != nil {
		t.Fatalf("findRemediationCandidates: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0 (expired candidate must not count as a fix): %+v", len(got), got)
	}
}

// Item 3's ranking rule: valid-with-document ranks ahead of expiring_soon.
func TestFindRemediationCandidates_RanksValidAheadOfExpiringSoon(t *testing.T) {
	f := newRemediationFixture(t)
	blocked := f.newCompany("Blocked Co", "Warsaw", "ambient")
	f.notHeld(blocked)
	soonCandidate := f.newCompany("Expiring Soon Co", "Warsaw", "ambient")
	f.heldValidWithDocument(soonCandidate, testAssessAgainst.Add(10*24*time.Hour).Format("2006-01-02")) // inside the 30-day window
	solidCandidate := f.newCompany("Solidly Valid Co", "Warsaw", "ambient")
	f.heldValidWithDocument(solidCandidate, "2030-01-01")

	got, err := findRemediationCandidates(f.conn, blocked, f.certTypeID, testAssessAgainst, testExpiringSoonWindow)
	if err != nil {
		t.Fatalf("findRemediationCandidates: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2: %+v", len(got), got)
	}
	if got[0].CompanyID != solidCandidate || got[0].RankTier != "valid_with_document" {
		t.Errorf("first candidate = %+v, want the solidly-valid one ranked first", got[0])
	}
	if got[1].CompanyID != soonCandidate || got[1].RankTier != "expiring_soon" {
		t.Errorf("second candidate = %+v, want the expiring_soon one ranked second", got[1])
	}
}

// A held-but-unverified claim (no document, or no verified_at) is
// "unknown" per compliance/engine.go's own gate, not a real fix — must be
// excluded the same as not_held/expired.
func TestFindRemediationCandidates_UnverifiedClaim_Excluded(t *testing.T) {
	f := newRemediationFixture(t)
	blocked := f.newCompany("Blocked Co", "Budapest", "ambient")
	f.notHeld(blocked)
	unverified := f.newCompany("Unverified Claim Co", "Budapest", "ambient")
	f.mustExec(
		"INSERT INTO company_certifications (company_id, certification_type_id, status, expires_at, reference_number, evidence_source) VALUES ($1, $2, 'held', '2030-01-01', 'REMED-002', 'test fixture: claimed, no document, no verification')",
		unverified, f.certTypeID,
	)

	got, err := findRemediationCandidates(f.conn, blocked, f.certTypeID, testAssessAgainst, testExpiringSoonWindow)
	if err != nil {
		t.Fatalf("findRemediationCandidates: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0 (unverified claim is not a real fix): %+v", len(got), got)
	}
}

// applyRemediationDecisions is a pure function — no DB needed to test it.
// Item 7: whether a remediation hint was given and accepted/rejected gets
// frozen onto the matching cell, not silently dropped.
func TestApplyRemediationDecisions_AttachesToMatchingStopCell(t *testing.T) {
	stopSeq := 1
	companyID := 49
	assessment := riskAssessmentResponse{
		Cells: []riskAssessmentCell{
			{StopSequence: 1, CertificationTypeID: 3},
			{StopSequence: 2, CertificationTypeID: 3},
		},
	}
	applyRemediationDecisions(&assessment, []remediationDecisionInput{
		{StopSequence: &stopSeq, CertificationTypeID: 3, Decision: "accepted", ChosenCompanyID: &companyID},
	})

	if assessment.Cells[0].RemediationDecision == nil {
		t.Fatal("cell 0 (stop 1) RemediationDecision is nil, want it set")
	}
	if assessment.Cells[0].RemediationDecision.Decision != "accepted" {
		t.Errorf("decision = %q, want accepted", assessment.Cells[0].RemediationDecision.Decision)
	}
	if assessment.Cells[0].RemediationDecision.ChosenCompanyID == nil || *assessment.Cells[0].RemediationDecision.ChosenCompanyID != companyID {
		t.Errorf("chosen_company_id = %v, want %d", assessment.Cells[0].RemediationDecision.ChosenCompanyID, companyID)
	}
	if assessment.Cells[1].RemediationDecision != nil {
		t.Errorf("cell 1 (stop 2) RemediationDecision = %+v, want nil (decision named stop 1 only)", assessment.Cells[1].RemediationDecision)
	}
}

func TestApplyRemediationDecisions_InvalidDecisionValue_Ignored(t *testing.T) {
	stopSeq := 1
	assessment := riskAssessmentResponse{Cells: []riskAssessmentCell{{StopSequence: 1, CertificationTypeID: 3}}}
	applyRemediationDecisions(&assessment, []remediationDecisionInput{
		{StopSequence: &stopSeq, CertificationTypeID: 3, Decision: "maybe-later"},
	})
	if assessment.Cells[0].RemediationDecision != nil {
		t.Errorf("RemediationDecision = %+v, want nil (not one of accepted/rejected)", assessment.Cells[0].RemediationDecision)
	}
}

// End-to-end through the real HTTP handler + a real snapshot round-trip —
// proves the decision actually survives being frozen into lane_assessments
// and read back, not just that the in-memory mutation works.
func TestLaneAssessment_RemediationDecision_PersistsInSnapshot(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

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

	userID := mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"remediation-decision-test", "remediation-decision-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	companyID := mustScanID("INSERT INTO companies (name, country, city, role) VALUES ($1, 'XX', 'Test City', 'manufacturer') RETURNING id", "Decision Test Co")
	certTypeID := mustScanID("INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Decision Test Cert', 'Test Body') RETURNING id", "DECTEST")
	productID := mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Decision Test Product")
	mustExec("INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode) VALUES ($1, $2, 'stop', '')", productID, certTypeID)
	laneID := mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", userID, productID)
	mustExec("INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival) VALUES ($1, 1, $2, '2027-01-05')", laneID, companyID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lane_stops WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", certTypeID)
		conn.Exec("DELETE FROM companies WHERE id=$1", companyID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	ctx := context.WithValue(context.Background(), userIDContextKey, userID)
	body := `[{"stop_sequence":1,"certification_type_id":` + strconv.Itoa(certTypeID) + `,"decision":"rejected"}]`
	createReq := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), strings.NewReader(body)).WithContext(ctx)
	createRec := httptest.NewRecorder()
	createLaneAssessment(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("createLaneAssessment status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	var created LaneAssessmentSummary
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("could not decode createLaneAssessment response: %v", err)
	}

	getReq := httptest.NewRequest(http.MethodGet, pathForAssessment(created.ID), nil).WithContext(ctx)
	getRec := httptest.NewRecorder()
	getLaneAssessment(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("getLaneAssessment status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if !strings.Contains(getRec.Body.String(), `"remediation_decision":{"decision":"rejected"`) {
		t.Errorf("re-fetched snapshot payload does not contain the recorded rejected decision: %s", getRec.Body.String())
	}
}

// Regression: the frontend's existing createLaneAssessment call (predating
// this feature) always POSTs "{}" as a generic empty body, never a bare
// empty body — caught live against the running dev server, where an
// initial version of the body-parsing change 400'd on exactly this input.
func TestLaneAssessment_EmptyObjectBody_TreatedAsNoDecisions(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	var userID, companyID, certTypeID, productID, laneID int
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

	userID = mustScanID(
		"INSERT INTO users (name, email, password) VALUES ($1, $2, 'x') RETURNING id",
		"empty-body-test", "empty-body-test-"+time.Now().Format("20060102150405.000000000")+"@example.com",
	)
	companyID = mustScanID("INSERT INTO companies (name, country, role) VALUES ($1, 'XX', 'manufacturer') RETURNING id", "Empty Body Test Co")
	certTypeID = mustScanID("INSERT INTO certification_types (code, name, issuing_body) VALUES ($1, 'Empty Body Test Cert', 'Test Body') RETURNING id", "EMPTYBODY")
	productID = mustScanID("INSERT INTO products (name) VALUES ($1) RETURNING id", "Empty Body Test Product")
	mustExec("INSERT INTO product_requirements (product_id, certification_type_id, applies_to, transport_mode) VALUES ($1, $2, 'stop', '')", productID, certTypeID)
	laneID = mustScanID("INSERT INTO lanes (owner_id, product_id, planned_departure_date) VALUES ($1, $2, '2027-01-01') RETURNING id", userID, productID)
	mustExec("INSERT INTO lane_stops (lane_id, sequence, company_id, expected_arrival) VALUES ($1, 1, $2, '2027-01-05')", laneID, companyID)

	t.Cleanup(func() {
		conn.Exec("DELETE FROM lane_assessments WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lane_stops WHERE lane_id=$1", laneID)
		conn.Exec("DELETE FROM lanes WHERE id=$1", laneID)
		conn.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID)
		conn.Exec("DELETE FROM products WHERE id=$1", productID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", certTypeID)
		conn.Exec("DELETE FROM companies WHERE id=$1", companyID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	ctx := context.WithValue(context.Background(), userIDContextKey, userID)
	req := httptest.NewRequest(http.MethodPost, pathForLaneAssessments(laneID), strings.NewReader("{}")).WithContext(ctx)
	rec := httptest.NewRecorder()
	createLaneAssessment(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLaneAssessment with {} body status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
