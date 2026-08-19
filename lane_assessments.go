package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RulesVersion identifies the exact scoring/status rules a snapshot was
// computed under (Blok 2, round 3) — bump this any time the compliance
// engine's weights, thresholds, or status rules change, so two snapshots
// taken under different versions can be told apart rather than silently
// compared as if they meant the same thing. Stored on every new
// lane_assessments row and never recomputed for an old one.
const RulesVersion = "compliance-rules-2026-08-19"

// LaneAssessmentSummary is the list-view shape for
// GET /api/lanes/{id}/assessments — id/created_at/overall_status/
// requested_by/rules_version/coverage only, no payload. Keeping the
// payload out of the list keeps it light; the full frozen snapshot is
// only ever fetched one at a time via GET /api/assessments/{id}.
type LaneAssessmentSummary struct {
	ID            int    `json:"id"`
	LaneID        int    `json:"lane_id"`
	RequestedBy   *int   `json:"requested_by"`
	CreatedAt     string `json:"created_at"`
	OverallStatus string `json:"overall_status"`
	RulesVersion  string `json:"rules_version"`
	// Coverage (Blok 2 item 2/7): fraction of cells that resolved to
	// something other than 'unknown' at snapshot time — a real, computed
	// number, not a fabricated "score" (see migration 0026's own comment).
	Coverage float64 `json:"coverage"`
}

// coverageFromSummary mirrors overallStatusFromSummary's own "read from
// the Summary that's already been computed, don't reinvent it" pattern.
// Zero cells (no product picked, or a no_requirements product) means
// nothing was left unchecked, so coverage is 1.0, not 0/0 -> NaN.
func coverageFromSummary(summary riskAssessmentSummary) float64 {
	if summary.TotalCells == 0 {
		return 1.0
	}
	return float64(summary.TotalCells-summary.UnknownCount) / float64(summary.TotalCells)
}

// LaneAssessmentDetail is the full-view shape for GET /api/assessments/{id}
// — everything from the summary plus the frozen payload (the exact
// riskAssessmentResponse JSON captured at CreatedAt).
type LaneAssessmentDetail struct {
	LaneAssessmentSummary
	Payload json.RawMessage `json:"payload"`
}

// overallStatusFromSummary picks the one-line verdict recorded on the
// lane_assessments row itself (so a caller listing snapshots doesn't have
// to unpack every payload just to show a status chip). Mirrors the same
// "no_requirements is its own outcome" rule the live engine uses — see
// compliance/engine.go's Summary.NoRequirements doc comment.
//
// One deliberate addition beyond just copying WorstStatus: the engine's
// own severity ranking never lets "unknown" compete to be the worst
// status (see compliance/engine.go's severity map doc comment) — its
// default/zero value is StatusValid, so a lane where EVERY cell is
// unknown reports WorstStatus "valid", which would be a actively
// misleading label to freeze onto a snapshot (it reads as "checked,
// found fine", not "nothing has been checked at all"). This function
// special-cases that one situation — TotalCells > 0 but all of them
// unknown — to "unknown" instead, without touching WorstStatus itself
// (GET .../risk-assessment's existing wire shape is unchanged).
func overallStatusFromSummary(summary riskAssessmentSummary) string {
	if summary.NoRequirements {
		return "no_requirements"
	}
	if summary.TotalCells > 0 && summary.UnknownCount == summary.TotalCells {
		return "unknown"
	}
	return summary.WorstStatus
}

// createLaneAssessment computes the lane's CURRENT compliance status via
// computeLaneRiskAssessment — the exact same function
// GET /api/lanes/{id}/risk-assessment calls, so there is exactly one
// implementation of the compliance rules to keep in sync — and freezes
// the result into a new lane_assessments row. This is the ONLY code path
// that ever writes to lane_assessments; GET .../risk-assessment never
// does (Этап 2, feature/ui-fixes-and-route-estimate follow-up).
func createLaneAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	laneID, err := laneIDFromAssessmentsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	windowDays := defaultExpiringSoonWindowDays
	if raw := r.URL.Query().Get("window_days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			http.Error(w, "window_days must be a non-negative integer", http.StatusBadRequest)
			return
		}
		windowDays = parsed
	}

	assessment, err := computeLaneRiskAssessment(laneID, userID, windowDays)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Lane not found", http.StatusNotFound)
			return
		}
		serverError(w, "createLaneAssessment compute", err)
		return
	}

	// Blok 1 item 7: an optional body naming which remediation hints were
	// accepted/rejected. No body, an empty body, and "{}" are all the same
	// "no decisions" case — the frontend's own createLaneAssessment call
	// predates this feature and always sends "{}" as a generic empty POST
	// body, so that has to keep meaning "nothing to record", not a parse
	// error (caught live: an actual curl against the running dev server
	// with body "{}" 400'd before this fix). A body that's neither empty/
	// "{}" nor a valid decisions array is a real client error.
	if r.Body != nil {
		raw, readErr := io.ReadAll(r.Body)
		trimmed := strings.TrimSpace(string(raw))
		if readErr == nil && trimmed != "" && trimmed != "{}" {
			var decisions []remediationDecisionInput
			if err := json.Unmarshal(raw, &decisions); err != nil {
				http.Error(w, "Invalid remediation decisions body", http.StatusBadRequest)
				return
			}
			applyRemediationDecisions(&assessment, decisions)
		}
	}

	payload, err := json.Marshal(assessment)
	if err != nil {
		serverError(w, "createLaneAssessment marshal", err)
		return
	}

	var result LaneAssessmentSummary
	var requestedBy sql.NullInt64
	var createdAt time.Time
	err = db.QueryRow(`
		INSERT INTO lane_assessments (lane_id, requested_by, overall_status, payload, rules_version, coverage)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, lane_id, requested_by, created_at, overall_status, rules_version, coverage`,
		laneID, userID, overallStatusFromSummary(assessment.Summary), payload, RulesVersion, coverageFromSummary(assessment.Summary),
	).Scan(&result.ID, &result.LaneID, &requestedBy, &createdAt, &result.OverallStatus, &result.RulesVersion, &result.Coverage)
	if err != nil {
		serverError(w, "createLaneAssessment insert", err)
		return
	}
	if requestedBy.Valid {
		id := int(requestedBy.Int64)
		result.RequestedBy = &id
	}
	result.CreatedAt = createdAt.Format(time.RFC3339)

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(result)
}

// listLaneAssessments returns every snapshot taken for a lane, newest
// first. Owner-scoped exactly like every other lane sub-resource — a lane
// that isn't the caller's own reads as 404, not 403 (laneOwnedByUser,
// shared with listLaneStops/listLaneLegs).
func listLaneAssessments(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	laneID, err := laneIDFromAssessmentsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "listLaneAssessments ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	rows, err := db.Query(`
		SELECT id, lane_id, requested_by, created_at, overall_status, rules_version, coverage
		FROM lane_assessments
		WHERE lane_id=$1
		ORDER BY created_at DESC`, laneID)
	if err != nil {
		serverError(w, "listLaneAssessments query", err)
		return
	}
	defer rows.Close()

	results := []LaneAssessmentSummary{}
	for rows.Next() {
		var s LaneAssessmentSummary
		var requestedBy sql.NullInt64
		var createdAt time.Time
		if err := rows.Scan(&s.ID, &s.LaneID, &requestedBy, &createdAt, &s.OverallStatus, &s.RulesVersion, &s.Coverage); err != nil {
			serverError(w, "listLaneAssessments scan", err)
			return
		}
		if requestedBy.Valid {
			id := int(requestedBy.Int64)
			s.RequestedBy = &id
		}
		s.CreatedAt = createdAt.Format(time.RFC3339)
		results = append(results, s)
	}
	json.NewEncoder(w).Encode(results)
}

// getLaneAssessment returns one frozen snapshot in full, including its
// payload. Ownership is checked by joining through lanes — a snapshot
// belongs to whoever owns the lane it was taken for, there is no separate
// per-assessment owner. A snapshot on someone else's lane (or a
// nonexistent id) reads as 404, same "don't reveal existence" rule as
// every other owner-scoped resource here.
func getLaneAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	assessmentID, err := parseIDFromPath(r.URL.Path, "/api/assessments/")
	if err != nil {
		http.Error(w, "Invalid assessment ID", http.StatusBadRequest)
		return
	}

	var detail LaneAssessmentDetail
	var requestedBy sql.NullInt64
	var createdAt time.Time
	var payload []byte
	err = db.QueryRow(`
		SELECT la.id, la.lane_id, la.requested_by, la.created_at, la.overall_status, la.rules_version, la.coverage, la.payload
		FROM lane_assessments la
		JOIN lanes l ON l.id = la.lane_id
		WHERE la.id=$1 AND l.owner_id=$2`,
		assessmentID, userID,
	).Scan(&detail.ID, &detail.LaneID, &requestedBy, &createdAt, &detail.OverallStatus, &detail.RulesVersion, &detail.Coverage, &payload)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Assessment not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLaneAssessment query", err)
		return
	}
	if requestedBy.Valid {
		id := int(requestedBy.Int64)
		detail.RequestedBy = &id
	}
	detail.CreatedAt = createdAt.Format(time.RFC3339)
	detail.Payload = json.RawMessage(payload)

	json.NewEncoder(w).Encode(detail)
}

// laneIDFromAssessmentsPath extracts {id} from
// "/api/lanes/{id}/assessments".
func laneIDFromAssessmentsPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[1] != "assessments" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}
