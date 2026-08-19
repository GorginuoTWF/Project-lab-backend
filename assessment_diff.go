package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// cellSnapshotFields is the subset of a frozen cell that diffing actually
// compares — item 6's own list: status, expiry date, document checksum,
// company. Used for both stop cells and leg cells, keyed differently by
// the caller.
type cellSnapshotFields struct {
	CompanyID      int     `json:"company_id"`
	CompanyName    string  `json:"company_name"`
	Status         string  `json:"status"`
	ExpiresAt      *string `json:"expires_at"`
	DocumentSHA256 *string `json:"document_sha256"`
}

type assessmentDiffEntry struct {
	Scope               string              `json:"scope"` // "stop" | "leg"
	StopSequence        *int                `json:"stop_sequence"`
	LegSequence         *int                `json:"leg_sequence"`
	CertificationTypeID int                 `json:"certification_type_id"`
	CertificationCode   string              `json:"certification_code"`
	Changed             []string            `json:"changed"` // subset of "status","expires_at","document_sha256","company"
	Before              *cellSnapshotFields `json:"before"`  // nil when this cell didn't exist in the "from" snapshot
	After               *cellSnapshotFields `json:"after"`   // nil when this cell no longer exists in the "to" snapshot
}

type assessmentDiffResponse struct {
	FromAssessmentID     int                   `json:"from_assessment_id"`
	ToAssessmentID       int                   `json:"to_assessment_id"`
	FromCreatedAt        string                `json:"from_created_at"`
	ToCreatedAt          string                `json:"to_created_at"`
	FromRulesVersion     string                `json:"from_rules_version"`
	ToRulesVersion       string                `json:"to_rules_version"`
	RulesVersionMismatch bool                  `json:"rules_version_mismatch"`
	Entries              []assessmentDiffEntry `json:"entries"`
}

// getLaneAssessmentDiff compares two frozen snapshots cell by cell —
// GET /api/assessments/{id}/diff?against={otherId} (Blok 2 item 6). Both
// must belong to lanes the caller owns (same ownership rule as
// getLaneAssessment); {id} and against may be given in either
// chronological order — the response always orders "from" as the older of
// the two and "to" as the newer, so "what changed" always reads forward in
// time regardless of which one was named in the URL.
func getLaneAssessmentDiff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	trimmed := strings.TrimPrefix(r.URL.Path, "/api/assessments/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[1] != "diff" {
		http.Error(w, "Invalid assessment ID", http.StatusBadRequest)
		return
	}
	idA, err := strconv.Atoi(parts[0])
	if err != nil {
		http.Error(w, "Invalid assessment ID", http.StatusBadRequest)
		return
	}

	againstRaw := r.URL.Query().Get("against")
	if againstRaw == "" {
		http.Error(w, "against query parameter is required", http.StatusBadRequest)
		return
	}
	idB, err := strconv.Atoi(againstRaw)
	if err != nil {
		http.Error(w, "against must be an integer assessment ID", http.StatusBadRequest)
		return
	}

	snapA, err := loadOwnedAssessment(idA, userID)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Assessment not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLaneAssessmentDiff load", err)
		return
	}
	snapB, err := loadOwnedAssessment(idB, userID)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Assessment not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLaneAssessmentDiff load", err)
		return
	}

	from, to := snapA, snapB
	if to.CreatedAt.Before(from.CreatedAt) {
		from, to = to, from
	}

	var fromPayload, toPayload riskAssessmentResponse
	if err := json.Unmarshal(from.Payload, &fromPayload); err != nil {
		serverError(w, "getLaneAssessmentDiff unmarshal from", err)
		return
	}
	if err := json.Unmarshal(to.Payload, &toPayload); err != nil {
		serverError(w, "getLaneAssessmentDiff unmarshal to", err)
		return
	}

	entries := diffCells(fromPayload, toPayload)

	resp := assessmentDiffResponse{
		FromAssessmentID:     from.ID,
		ToAssessmentID:       to.ID,
		FromCreatedAt:        from.CreatedAt.Format(time.RFC3339),
		ToCreatedAt:          to.CreatedAt.Format(time.RFC3339),
		FromRulesVersion:     from.RulesVersion,
		ToRulesVersion:       to.RulesVersion,
		RulesVersionMismatch: from.RulesVersion != to.RulesVersion,
		Entries:              entries,
	}
	json.NewEncoder(w).Encode(resp)
}

type ownedAssessment struct {
	ID           int
	CreatedAt    time.Time
	RulesVersion string
	Payload      []byte
}

func loadOwnedAssessment(id, userID int) (ownedAssessment, error) {
	var a ownedAssessment
	err := db.QueryRow(`
		SELECT la.id, la.created_at, la.rules_version, la.payload
		FROM lane_assessments la
		JOIN lanes l ON l.id = la.lane_id
		WHERE la.id=$1 AND l.owner_id=$2`,
		id, userID,
	).Scan(&a.ID, &a.CreatedAt, &a.RulesVersion, &a.Payload)
	return a, err
}

// diffCells compares stop cells and leg cells independently, keyed by
// (stop_sequence, certification_type_id) / (leg_sequence,
// certification_type_id) — a cell present in only one snapshot (a stop
// added/removed between the two evaluations) still gets an entry, with
// Before or After left nil rather than silently dropped.
func diffCells(from, to riskAssessmentResponse) []assessmentDiffEntry {
	type stopKey struct{ seq, certID int }
	fromStops := map[stopKey]riskAssessmentCell{}
	for _, c := range from.Cells {
		fromStops[stopKey{c.StopSequence, c.CertificationTypeID}] = c
	}
	toStops := map[stopKey]riskAssessmentCell{}
	for _, c := range to.Cells {
		toStops[stopKey{c.StopSequence, c.CertificationTypeID}] = c
	}

	seen := map[stopKey]bool{}
	var entries []assessmentDiffEntry
	appendStopEntry := func(key stopKey) {
		if seen[key] {
			return
		}
		seen[key] = true
		beforeCell, hasBefore := fromStops[key]
		afterCell, hasAfter := toStops[key]
		var before, after *cellSnapshotFields
		var code string
		if hasBefore {
			before = &cellSnapshotFields{CompanyID: beforeCell.CompanyID, CompanyName: beforeCell.CompanyName, Status: beforeCell.Status, ExpiresAt: beforeCell.ExpiresAt, DocumentSHA256: beforeCell.DocumentSHA256}
			code = beforeCell.CertificationCode
		}
		if hasAfter {
			after = &cellSnapshotFields{CompanyID: afterCell.CompanyID, CompanyName: afterCell.CompanyName, Status: afterCell.Status, ExpiresAt: afterCell.ExpiresAt, DocumentSHA256: afterCell.DocumentSHA256}
			code = afterCell.CertificationCode
		}
		changed := diffFields(before, after)
		if len(changed) == 0 {
			return // identical on every compared field — not a real change
		}
		seq := key.seq
		entries = append(entries, assessmentDiffEntry{
			Scope: "stop", StopSequence: &seq, CertificationTypeID: key.certID, CertificationCode: code,
			Changed: changed, Before: before, After: after,
		})
	}
	for key := range fromStops {
		appendStopEntry(key)
	}
	for key := range toStops {
		appendStopEntry(key)
	}

	type legKey struct{ seq, certID int }
	fromLegs := map[legKey]riskAssessmentLegCell{}
	for _, c := range from.LegCells {
		fromLegs[legKey{c.LegSequence, c.CertificationTypeID}] = c
	}
	toLegs := map[legKey]riskAssessmentLegCell{}
	for _, c := range to.LegCells {
		toLegs[legKey{c.LegSequence, c.CertificationTypeID}] = c
	}
	seenLeg := map[legKey]bool{}
	appendLegEntry := func(key legKey) {
		if seenLeg[key] {
			return
		}
		seenLeg[key] = true
		beforeCell, hasBefore := fromLegs[key]
		afterCell, hasAfter := toLegs[key]
		var before, after *cellSnapshotFields
		var code string
		if hasBefore {
			companyID := 0
			if beforeCell.CarrierCompanyID != nil {
				companyID = *beforeCell.CarrierCompanyID
			}
			name := ""
			if beforeCell.CarrierCompanyName != nil {
				name = *beforeCell.CarrierCompanyName
			}
			before = &cellSnapshotFields{CompanyID: companyID, CompanyName: name, Status: beforeCell.Status, ExpiresAt: beforeCell.ExpiresAt, DocumentSHA256: beforeCell.DocumentSHA256}
			code = beforeCell.CertificationCode
		}
		if hasAfter {
			companyID := 0
			if afterCell.CarrierCompanyID != nil {
				companyID = *afterCell.CarrierCompanyID
			}
			name := ""
			if afterCell.CarrierCompanyName != nil {
				name = *afterCell.CarrierCompanyName
			}
			after = &cellSnapshotFields{CompanyID: companyID, CompanyName: name, Status: afterCell.Status, ExpiresAt: afterCell.ExpiresAt, DocumentSHA256: afterCell.DocumentSHA256}
			code = afterCell.CertificationCode
		}
		changed := diffFields(before, after)
		if len(changed) == 0 {
			return
		}
		seq := key.seq
		entries = append(entries, assessmentDiffEntry{
			Scope: "leg", LegSequence: &seq, CertificationTypeID: key.certID, CertificationCode: code,
			Changed: changed, Before: before, After: after,
		})
	}
	for key := range fromLegs {
		appendLegEntry(key)
	}
	for key := range toLegs {
		appendLegEntry(key)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Scope != entries[j].Scope {
			return entries[i].Scope < entries[j].Scope
		}
		seqI, seqJ := 0, 0
		if entries[i].StopSequence != nil {
			seqI = *entries[i].StopSequence
		} else if entries[i].LegSequence != nil {
			seqI = *entries[i].LegSequence
		}
		if entries[j].StopSequence != nil {
			seqJ = *entries[j].StopSequence
		} else if entries[j].LegSequence != nil {
			seqJ = *entries[j].LegSequence
		}
		if seqI != seqJ {
			return seqI < seqJ
		}
		return entries[i].CertificationTypeID < entries[j].CertificationTypeID
	})

	return entries
}

func diffFields(before, after *cellSnapshotFields) []string {
	if before == nil || after == nil {
		if before == nil && after == nil {
			return nil
		}
		return []string{"presence"}
	}
	var changed []string
	if before.Status != after.Status {
		changed = append(changed, "status")
	}
	if !stringPtrEqual(before.ExpiresAt, after.ExpiresAt) {
		changed = append(changed, "expires_at")
	}
	if !stringPtrEqual(before.DocumentSHA256, after.DocumentSHA256) {
		changed = append(changed, "document_sha256")
	}
	if before.CompanyID != after.CompanyID {
		changed = append(changed, "company")
	}
	return changed
}

func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
