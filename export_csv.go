package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// csvColumnHeaders is the fixed column set for both export endpoints
// below — the live one and the frozen-snapshot one — so a downstream
// consumer (spreadsheet, script) sees the exact same shape regardless of
// which it pulled from.
var csvColumnHeaders = []string{
	"stop_sequence", "company", "certification_type", "status",
	"certificate_number", "issuing_body", "valid_from", "valid_to",
	"has_document", "sha256",
}

// writeRiskAssessmentCSV writes only the STOP cells (not leg cells) —
// the task's column set (stop_sequence, ...) is stop-shaped, and a leg
// row would need a different key column entirely rather than a
// stop_sequence that doesn't apply to it.
func writeRiskAssessmentCSV(w http.ResponseWriter, assessment riskAssessmentResponse) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(csvColumnHeaders); err != nil {
		return err
	}
	for _, cell := range assessment.Cells {
		row := []string{
			strconv.Itoa(cell.StopSequence),
			cell.CompanyName,
			cell.CertificationCode,
			cell.Status,
			derefOrEmpty(cell.ReferenceNumber),
			cell.IssuingBody,
			derefOrEmpty(cell.IssuedAt),
			derefOrEmpty(cell.ExpiresAt),
			strconv.FormatBool(cell.HasDocument),
			derefOrEmpty(cell.DocumentSHA256),
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func derefOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// exportLaneRiskAssessmentCSV is GET /api/lanes/{id}/risk-assessment/export
// (Этап 5) — the live assessment (via computeLaneRiskAssessment, same as
// GET .../risk-assessment; still strictly read-only, no snapshot is
// created) as a downloadable CSV. PDF was considered and deliberately NOT
// built — see the final report for why (a dynamic tabular PDF renderer
// from raw bytes, stdlib-only, is a materially larger and more fragile
// undertaking than tools/gencerts' fixed, hand-authored sample documents;
// the task said to stop and explain rather than force it).
func exportLaneRiskAssessmentCSV(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(userIDContextKey).(int)

	laneID, err := laneIDFromExportPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	if format := r.URL.Query().Get("format"); format != "" && format != "csv" {
		http.Error(w, `Only format=csv is supported`, http.StatusBadRequest)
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
		serverError(w, "exportLaneRiskAssessmentCSV compute", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="lane-%d-risk-assessment.csv"`, laneID))
	if err := writeRiskAssessmentCSV(w, assessment); err != nil {
		log.Println("exportLaneRiskAssessmentCSV write:", err)
	}
}

// exportLaneAssessmentCSV is GET /api/assessments/{id}/export (Этап 5) —
// the same CSV shape, but read from a FROZEN snapshot's stored payload
// rather than a live computation. The snapshot's own date is written as
// a leading "# " comment line before the header row (a common, widely-
// tolerated convention for carrying a little metadata in an otherwise
// plain CSV — e.g. pandas' read_csv(comment='#')) and also included in
// the download filename, so it survives even if a consumer strips
// comment lines.
func exportLaneAssessmentCSV(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(userIDContextKey).(int)

	assessmentID, err := assessmentIDFromExportPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid assessment ID", http.StatusBadRequest)
		return
	}

	if format := r.URL.Query().Get("format"); format != "" && format != "csv" {
		http.Error(w, `Only format=csv is supported`, http.StatusBadRequest)
		return
	}

	var createdAt time.Time
	var payload []byte
	err = db.QueryRow(`
		SELECT la.created_at, la.payload
		FROM lane_assessments la
		JOIN lanes l ON l.id = la.lane_id
		WHERE la.id=$1 AND l.owner_id=$2`,
		assessmentID, userID,
	).Scan(&createdAt, &payload)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Assessment not found", http.StatusNotFound)
			return
		}
		serverError(w, "exportLaneAssessmentCSV query", err)
		return
	}
	createdAtStr := createdAt.Format(time.RFC3339)

	var assessment riskAssessmentResponse
	if err := json.Unmarshal(payload, &assessment); err != nil {
		serverError(w, "exportLaneAssessmentCSV unmarshal payload", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="assessment-%d-%s.csv"`, assessmentID, createdAtStr[:10]))
	fmt.Fprintf(w, "# Snapshot from %s — read-only, does not reflect later changes\n", createdAtStr)
	if err := writeRiskAssessmentCSV(w, assessment); err != nil {
		log.Println("exportLaneAssessmentCSV write:", err)
	}
}

// laneIDFromExportPath extracts {id} from
// "/api/lanes/{id}/risk-assessment/export".
func laneIDFromExportPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 3 || parts[1] != "risk-assessment" || parts[2] != "export" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}

// assessmentIDFromExportPath extracts {id} from
// "/api/assessments/{id}/export".
func assessmentIDFromExportPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/assessments/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[1] != "export" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}
