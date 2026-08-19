package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example/compliance"
)

const defaultExpiringSoonWindowDays = 30

// riskAssessmentCell is the wire shape for one (stop x requirement) result.
// Every field the compliance engine can explain is included — the point of
// this endpoint is that the caller never has to ask "why" separately.
type riskAssessmentCell struct {
	StopSequence        int     `json:"stop_sequence"`
	CompanyID           int     `json:"company_id"`
	CompanyName         string  `json:"company_name"`
	CertificationTypeID int     `json:"certification_type_id"`
	CertificationCode   string  `json:"certification_code"`
	CertificationName   string  `json:"certification_name"`
	IssuingBody         string  `json:"issuing_body"`
	Status              string  `json:"status"`
	Reason              string  `json:"reason"`
	IssuedAt            *string `json:"issued_at"`
	ExpiresAt           *string `json:"expires_at"`
	EvidenceSource      string  `json:"evidence_source"`
	AssessedAgainst     string  `json:"assessed_against"`
	Approximate         bool    `json:"approximate"`

	// Detail-panel fields (Stage 3): nil/false whenever there is no
	// company_certifications row at all for this (company, certification
	// type) pair — i.e. exactly the "unknown" case, which the frontend
	// panel is expected to explain as "no record", not as an empty/broken
	// document viewer.
	CompanyCertificationID *int    `json:"company_certification_id"`
	ReferenceNumber        *string `json:"reference_number"`
	HasDocument            bool    `json:"has_document"`
	DocumentSHA256         *string `json:"document_sha256"`
	DocumentSizeBytes      *int64  `json:"document_size_bytes"`
	// Verified/VerifiedAt (Task 4 hardening) tell the panel WHY a
	// held-with-a-document record can still be "unknown": it hasn't been
	// signed off by an auditor_qa/admin yet — see compliance/engine.go's
	// document+verification gate.
	Verified   bool    `json:"verified"`
	VerifiedAt *string `json:"verified_at"`

	// Remediation (Blok 1, round 3): who else, in the same city, holds this
	// exact certification type valid/expiring_soon right now — see
	// remediation.go. Only ever populated for not_held/expired cells (a
	// "why" without a "what now" is half the tool, per this round's own
	// framing); nil (not an empty array) for every other status, so the
	// frontend can tell "not applicable" apart from "searched, found none".
	// omitempty deliberately NOT used here: Go's encoding/json can't tell a
	// nil slice apart from an empty one under omitempty, which would
	// collapse "not applicable to this status" (nil -> absent) and
	// "searched this city, found nobody" (empty [] -> also absent under
	// omitempty) into the same missing field — exactly the ambiguity item
	// 4 says must stay visible. nil marshals to JSON null; an explicit
	// []remediationCandidate{} marshals to [].
	Remediation []remediationCandidate `json:"remediation"`
	// RemediationDecision is only ever set by createLaneAssessment when the
	// POST body names this exact cell (Blok 1 item 7) — nil on every live
	// GET .../risk-assessment response, since that endpoint takes no body
	// and is never the thing being decided about.
	RemediationDecision *remediationDecisionRecord `json:"remediation_decision,omitempty"`
}

// riskAssessmentLeg is the wire shape for one lane_legs row on its own —
// separate from riskAssessmentLegCell, since a leg can legitimately have
// zero applicable requirements (e.g. no leg-scoped requirement matches its
// transport mode) and still needs to be shown between its two stops with
// its carrier and transport mode (Stage 6 of CARRIER_COMPLIANCE_PROMPT.md).
type riskAssessmentLeg struct {
	Sequence           int     `json:"sequence"`
	FromStopSequence   int     `json:"from_stop_sequence"`
	ToStopSequence     int     `json:"to_stop_sequence"`
	CarrierCompanyID   *int    `json:"carrier_company_id"`
	CarrierCompanyName *string `json:"carrier_company_name"`
	TransportMode      string  `json:"transport_mode"`
	// ExpectedDurationHours is nil when lead time hasn't been entered for
	// this leg (Блок 1, round 2: nullable, distinguishable from an
	// explicit 0 — see migrations/0023_nullable_dates_and_duration.sql).
	ExpectedDurationHours *float64 `json:"expected_duration_hours"`
}

// riskAssessmentLegCell mirrors riskAssessmentCell for a (leg x
// requirement) pair — same detail-panel fields, same "unknown means no
// carrier or no record" semantics, just keyed on LegSequence instead of
// StopSequence.
type riskAssessmentLegCell struct {
	LegSequence         int     `json:"leg_sequence"`
	CarrierCompanyID    *int    `json:"carrier_company_id"`
	CarrierCompanyName  *string `json:"carrier_company_name"`
	CertificationTypeID int     `json:"certification_type_id"`
	CertificationCode   string  `json:"certification_code"`
	CertificationName   string  `json:"certification_name"`
	IssuingBody         string  `json:"issuing_body"`
	Status              string  `json:"status"`
	Reason              string  `json:"reason"`
	ExpiresAt           *string `json:"expires_at"`
	EvidenceSource      string  `json:"evidence_source"`
	AssessedAgainst     string  `json:"assessed_against"`
	Approximate         bool    `json:"approximate"`

	CompanyCertificationID *int    `json:"company_certification_id"`
	ReferenceNumber        *string `json:"reference_number"`
	HasDocument            bool    `json:"has_document"`
	DocumentSHA256         *string `json:"document_sha256"`
	DocumentSizeBytes      *int64  `json:"document_size_bytes"`
	// Verified/VerifiedAt (Task 4 hardening) tell the panel WHY a
	// held-with-a-document record can still be "unknown": it hasn't been
	// signed off by an auditor_qa/admin yet — see compliance/engine.go's
	// document+verification gate.
	Verified   bool    `json:"verified"`
	VerifiedAt *string `json:"verified_at"`

	// See riskAssessmentCell.Remediation's own doc comment — same rule,
	// keyed on the leg's carrier company instead of a stop's company.
	// omitempty deliberately NOT used here: Go's encoding/json can't tell a
	// nil slice apart from an empty one under omitempty, which would
	// collapse "not applicable to this status" (nil -> absent) and
	// "searched this city, found nobody" (empty [] -> also absent under
	// omitempty) into the same missing field — exactly the ambiguity item
	// 4 says must stay visible. nil marshals to JSON null; an explicit
	// []remediationCandidate{} marshals to [].
	Remediation []remediationCandidate `json:"remediation"`
	// RemediationDecision is only ever set by createLaneAssessment when the
	// POST body names this exact cell (Blok 1 item 7) — nil on every live
	// GET .../risk-assessment response, since that endpoint takes no body
	// and is never the thing being decided about.
	RemediationDecision *remediationDecisionRecord `json:"remediation_decision,omitempty"`
}

type riskAssessmentSummary struct {
	CountByStatus     map[string]int `json:"count_by_status"`
	WorstStopSequence *int           `json:"worst_stop_sequence"`
	WorstLegSequence  *int           `json:"worst_leg_sequence"`
	WorstEntityType   string         `json:"worst_entity_type"`
	WorstStatus       string         `json:"worst_status"`
	UnknownCount      int            `json:"unknown_count"`
	TotalCells        int            `json:"total_cells"`
	// NoRequirements is true when the lane's product has zero
	// product_requirements rows — "certificates not required" (feature/
	// product-catalog, Stage 3), a real outcome distinct from both a clean
	// pass and an evidence gap. It's also true when ProductID is nil (no
	// product picked at all, so trivially zero requirements) — callers
	// should check ProductID first and only read this flag once a product
	// is actually selected, the same way the frontend already has to.
	NoRequirements bool `json:"no_requirements"`
}

type riskAssessmentResponse struct {
	LaneID                 int                     `json:"lane_id"`
	ProductID              *int                    `json:"product_id"`
	ExpiringSoonWindowDays int                     `json:"expiring_soon_window_days"`
	Cells                  []riskAssessmentCell    `json:"cells"`
	Legs                   []riskAssessmentLeg     `json:"legs"`
	LegCells               []riskAssessmentLegCell `json:"leg_cells"`
	Summary                riskAssessmentSummary   `json:"summary"`
}

func getLaneRiskAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	laneID, err := laneIDFromRiskAssessmentPath(r.URL.Path)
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

	// This handler is read-only by design (Этап 2, feature/ui-fixes-and-
	// route-estimate follow-up) — it must NEVER write a lane_assessments
	// row. Freezing a snapshot is an explicit, separate action
	// (createLaneAssessment / POST .../assessments); a GET that silently
	// persisted state would make "how many times was this viewed" and
	// "how many snapshots exist" the same number, which defeats the
	// point of a snapshot being a deliberate record.
	resp, err := computeLaneRiskAssessment(laneID, userID, windowDays)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Lane not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLaneRiskAssessment", err)
		return
	}

	json.NewEncoder(w).Encode(resp)
}

// computeLaneRiskAssessment is the one place the live risk-assessment
// computation happens — both getLaneRiskAssessment (GET, read-only) and
// createLaneAssessment (POST, freezes the result returned here into
// lane_assessments) call this and nothing else, so there is exactly one
// implementation of "what does this lane's compliance status look like
// right now" to keep in sync. Returns sql.ErrNoRows when the lane doesn't
// exist or isn't owned by userID (same as loadLaneForAssessment).
func computeLaneRiskAssessment(laneID, userID, windowDays int) (riskAssessmentResponse, error) {
	lane, err := loadLaneForAssessment(laneID, userID)
	if err != nil {
		return riskAssessmentResponse{}, err
	}

	stops, companyNames, err := loadLaneStopsForAssessment(laneID)
	if err != nil {
		return riskAssessmentResponse{}, fmt.Errorf("load stops: %w", err)
	}

	legs, legRows, err := loadLaneLegsForAssessment(laneID)
	if err != nil {
		return riskAssessmentResponse{}, fmt.Errorf("load legs: %w", err)
	}

	var requirements []compliance.Requirement
	certTypes := map[int]certTypeInfo{}
	if lane.ProductID != nil {
		requirements, certTypes, err = loadRequirementsForAssessment(*lane.ProductID)
		if err != nil {
			return riskAssessmentResponse{}, fmt.Errorf("load requirements: %w", err)
		}
	}

	// Carriers are companies too, so the same latestRecordByCompanyAndType
	// lookup the engine uses for stop companies covers leg carriers as
	// well — the two just need to be loaded into the same companyIDs set.
	companyIDs := make([]int, 0, len(stops)+len(legs))
	for _, s := range stops {
		companyIDs = append(companyIDs, s.CompanyID)
	}
	for _, l := range legs {
		if l.CarrierCompanyID != nil {
			companyIDs = append(companyIDs, *l.CarrierCompanyID)
		}
	}
	records, certDetails, err := loadCertRecordsForAssessment(companyIDs)
	if err != nil {
		return riskAssessmentResponse{}, fmt.Errorf("load records: %w", err)
	}

	// Blok 1 (round 2): the assessment anchor is always the moment this
	// evaluation is actually running — never a user-typed departure date
	// (the UI no longer collects one; lanes.planned_departure_date is kept
	// nullable and unread here on purpose, see migrations/
	// 0023_nullable_dates_and_duration.sql). Each stop's own ETA is then
	// computed inside the engine from cumulative leg durations.
	assessmentDate := time.Now()

	result := compliance.AssessLaneWithLegs(stops, legs, requirements, records, assessmentDate, time.Duration(windowDays)*24*time.Hour)

	cells := make([]riskAssessmentCell, 0, len(result.Cells))
	for _, c := range result.Cells {
		var expiresAt *string
		if c.ExpiresAt != nil {
			s := c.ExpiresAt.Format(dateLayout)
			expiresAt = &s
		}
		ct := certTypes[c.CertificationTypeID]

		cell := riskAssessmentCell{
			StopSequence:        c.StopSequence,
			CompanyID:           c.CompanyID,
			CompanyName:         companyNames[c.CompanyID],
			CertificationTypeID: c.CertificationTypeID,
			CertificationCode:   ct.Code,
			CertificationName:   ct.Name,
			IssuingBody:         ct.IssuingBody,
			Status:              string(c.Status),
			Reason:              c.Reason,
			ExpiresAt:           expiresAt,
			EvidenceSource:      c.EvidenceSource,
			AssessedAgainst:     c.AssessedAgainst.Format(dateLayout),
			Approximate:         c.Approximate,
		}

		// detail, ok is false exactly when there is no company_certifications
		// row at all for this pair — the "unknown" case — so the panel
		// fields are simply left at their zero values (nil/false) rather
		// than pointing at a record that doesn't exist.
		if detail, ok := certDetails[[2]int{c.CompanyID, c.CertificationTypeID}]; ok {
			id := detail.ID
			cell.CompanyCertificationID = &id
			ref := detail.ReferenceNumber
			cell.ReferenceNumber = &ref
			cell.IssuedAt = detail.IssuedAt
			cell.HasDocument = detail.HasDocument
			cell.DocumentSHA256 = detail.DocumentSHA256
			cell.DocumentSizeBytes = detail.DocumentSizeBytes
			cell.Verified = detail.Verified
			cell.VerifiedAt = detail.VerifiedAt
		}

		if c.Status == compliance.StatusNotHeld || c.Status == compliance.StatusExpired {
			remediation, err := findRemediationCandidates(db, c.CompanyID, c.CertificationTypeID, assessmentDate, time.Duration(windowDays)*24*time.Hour)
			if err != nil {
				return riskAssessmentResponse{}, fmt.Errorf("find remediation for stop %d cert %d: %w", c.StopSequence, c.CertificationTypeID, err)
			}
			cell.Remediation = remediation
		}

		cells = append(cells, cell)
	}

	// carrierNames is keyed by leg sequence, not company id, since
	// legRows already carries the joined company name per leg — reused
	// below for the leg cells too so a second join/lookup isn't needed.
	carrierNamesByLeg := make(map[int]*string, len(legRows))
	for _, l := range legRows {
		carrierNamesByLeg[l.Sequence] = l.CarrierCompanyName
	}

	legCells := make([]riskAssessmentLegCell, 0, len(result.LegCells))
	for _, c := range result.LegCells {
		var expiresAt *string
		if c.ExpiresAt != nil {
			s := c.ExpiresAt.Format(dateLayout)
			expiresAt = &s
		}
		ct := certTypes[c.CertificationTypeID]

		cell := riskAssessmentLegCell{
			LegSequence:         c.LegSequence,
			CarrierCompanyID:    c.CarrierCompanyID,
			CarrierCompanyName:  carrierNamesByLeg[c.LegSequence],
			CertificationTypeID: c.CertificationTypeID,
			CertificationCode:   ct.Code,
			CertificationName:   ct.Name,
			IssuingBody:         ct.IssuingBody,
			Status:              string(c.Status),
			Reason:              c.Reason,
			ExpiresAt:           expiresAt,
			EvidenceSource:      c.EvidenceSource,
			AssessedAgainst:     c.AssessedAgainst.Format(dateLayout),
			Approximate:         c.Approximate,
		}

		if c.CarrierCompanyID != nil {
			if detail, ok := certDetails[[2]int{*c.CarrierCompanyID, c.CertificationTypeID}]; ok {
				id := detail.ID
				cell.CompanyCertificationID = &id
				ref := detail.ReferenceNumber
				cell.ReferenceNumber = &ref
				cell.HasDocument = detail.HasDocument
				cell.DocumentSHA256 = detail.DocumentSHA256
				cell.DocumentSizeBytes = detail.DocumentSizeBytes
				cell.Verified = detail.Verified
				cell.VerifiedAt = detail.VerifiedAt
			}

			if c.Status == compliance.StatusNotHeld || c.Status == compliance.StatusExpired {
				remediation, err := findRemediationCandidates(db, *c.CarrierCompanyID, c.CertificationTypeID, assessmentDate, time.Duration(windowDays)*24*time.Hour)
				if err != nil {
					return riskAssessmentResponse{}, fmt.Errorf("find remediation for leg %d cert %d: %w", c.LegSequence, c.CertificationTypeID, err)
				}
				cell.Remediation = remediation
			}
		}

		legCells = append(legCells, cell)
	}

	countByStatus := make(map[string]int, len(result.Summary.CountByStatus))
	for status, count := range result.Summary.CountByStatus {
		countByStatus[string(status)] = count
	}

	return riskAssessmentResponse{
		LaneID:                 laneID,
		ProductID:              lane.ProductID,
		ExpiringSoonWindowDays: windowDays,
		Cells:                  cells,
		Legs:                   legRows,
		LegCells:               legCells,
		Summary: riskAssessmentSummary{
			CountByStatus:     countByStatus,
			WorstStopSequence: result.Summary.WorstStopSequence,
			WorstLegSequence:  result.Summary.WorstLegSequence,
			WorstEntityType:   result.Summary.WorstEntityType,
			WorstStatus:       string(result.Summary.WorstStatus),
			UnknownCount:      result.Summary.UnknownCount,
			TotalCells:        result.Summary.TotalCells,
			NoRequirements:    result.Summary.NoRequirements,
		},
	}, nil
}

func loadLaneForAssessment(laneID, userID int) (Lane, error) {
	row := db.QueryRow("SELECT id, owner_id, product_id, planned_departure_date FROM lanes WHERE id=$1 AND owner_id=$2", laneID, userID)
	return scanLane(row)
}

// loadLaneStopsForAssessment no longer selects expected_arrival — the
// engine computes each stop's ETA itself from cumulative leg durations
// (Блок 1, round 2). The column stays in the schema (nullable, unused by
// this path) rather than being dropped.
func loadLaneStopsForAssessment(laneID int) ([]compliance.Stop, map[int]string, error) {
	rows, err := db.Query(`
		SELECT ls.sequence, ls.company_id, c.name
		FROM lane_stops ls
		JOIN companies c ON c.id = ls.company_id
		WHERE ls.lane_id=$1
		ORDER BY ls.sequence`, laneID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var stops []compliance.Stop
	names := map[int]string{}
	for rows.Next() {
		var sequence, companyID int
		var name string
		if err := rows.Scan(&sequence, &companyID, &name); err != nil {
			return nil, nil, err
		}
		stops = append(stops, compliance.Stop{Sequence: sequence, CompanyID: companyID})
		names[companyID] = name
	}
	return stops, names, rows.Err()
}

// loadLaneLegsForAssessment returns both the compliance.Leg slice
// AssessLaneWithLegs needs and the display-oriented riskAssessmentLeg rows
// (with the carrier's resolved name) — a leg with zero applicable
// requirements still needs to show up in the response (Stage 6 of
// CARRIER_COMPLIANCE_PROMPT.md), which is why this is a separate list
// from the per-requirement leg cells built in getLaneRiskAssessment.
func loadLaneLegsForAssessment(laneID int) ([]compliance.Leg, []riskAssessmentLeg, error) {
	rows, err := db.Query(`
		SELECT ll.sequence, ll.from_stop_sequence, ll.to_stop_sequence, ll.carrier_company_id,
		       ll.transport_mode, ll.expected_duration_hours, c.name
		FROM lane_legs ll
		LEFT JOIN companies c ON c.id = ll.carrier_company_id
		WHERE ll.lane_id=$1
		ORDER BY ll.sequence`, laneID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var legs []compliance.Leg
	var legRows []riskAssessmentLeg
	for rows.Next() {
		var sequence, fromSeq, toSeq int
		var carrierCompanyID sql.NullInt64
		var transportMode string
		var durationHours sql.NullFloat64
		var carrierName sql.NullString
		if err := rows.Scan(&sequence, &fromSeq, &toSeq, &carrierCompanyID, &transportMode, &durationHours, &carrierName); err != nil {
			return nil, nil, err
		}

		leg := compliance.Leg{
			Sequence: sequence, FromStopSequence: fromSeq, ToStopSequence: toSeq,
			TransportMode: transportMode,
		}
		row := riskAssessmentLeg{
			Sequence: sequence, FromStopSequence: fromSeq, ToStopSequence: toSeq,
			TransportMode: transportMode,
		}
		if durationHours.Valid {
			leg.ExpectedDurationHours = &durationHours.Float64
			row.ExpectedDurationHours = &durationHours.Float64
		}
		if carrierCompanyID.Valid {
			id := int(carrierCompanyID.Int64)
			leg.CarrierCompanyID = &id
			row.CarrierCompanyID = &id
		}
		if carrierName.Valid {
			row.CarrierCompanyName = &carrierName.String
		}

		legs = append(legs, leg)
		legRows = append(legRows, row)
	}
	return legs, legRows, rows.Err()
}

// certTypeInfo carries the certification_types columns the detail panel
// needs to display alongside a cell (Stage 3) — separate from
// compliance.Requirement, which the engine only needs the id from.
type certTypeInfo struct {
	Code        string
	Name        string
	IssuingBody string
}

func loadRequirementsForAssessment(productID int) ([]compliance.Requirement, map[int]certTypeInfo, error) {
	rows, err := db.Query(`
		SELECT ct.id, ct.code, ct.name, ct.issuing_body, pr.applies_to, pr.transport_mode
		FROM product_requirements pr
		JOIN certification_types ct ON ct.id = pr.certification_type_id
		WHERE pr.product_id=$1
		ORDER BY ct.code`, productID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var reqs []compliance.Requirement
	info := map[int]certTypeInfo{}
	for rows.Next() {
		var id int
		var ct certTypeInfo
		var appliesTo, transportMode string
		if err := rows.Scan(&id, &ct.Code, &ct.Name, &ct.IssuingBody, &appliesTo, &transportMode); err != nil {
			return nil, nil, err
		}
		reqs = append(reqs, compliance.Requirement{
			CertificationTypeID: id,
			AppliesTo:           compliance.RequirementScope(appliesTo),
			TransportMode:       transportMode,
		})
		info[id] = ct
	}
	return reqs, info, rows.Err()
}

// certAssessmentDetail carries the Stage 3 detail-panel fields for one
// company_certifications row — id, reference number, and document
// metadata — none of which the compliance engine itself needs to compute
// a status, so they're kept out of compliance.CertRecord and looked up
// separately by (company_id, certification_type_id).
type certAssessmentDetail struct {
	ID                int
	ReferenceNumber   string
	IssuedAt          *string
	HasDocument       bool
	DocumentSHA256    *string
	DocumentSizeBytes *int64
	Verified          bool
	VerifiedAt        *string
}

// loadCertRecordsForAssessment returns both the compliance.CertRecord
// slice AssessLane needs and a side map of the extra per-record detail
// the Stage 3 UI panel needs. Demo data never has more than one
// company_certifications row per (company, certification type) pair, so
// the map's last-write-wins behavior on duplicates is an accepted
// simplification here rather than replicating AssessLane's own
// most-recent-record tie-break logic a second time.
func loadCertRecordsForAssessment(companyIDs []int) ([]compliance.CertRecord, map[[2]int]certAssessmentDetail, error) {
	if len(companyIDs) == 0 {
		return nil, nil, nil
	}

	placeholders := make([]string, len(companyIDs))
	args := make([]any, len(companyIDs))
	for i, id := range companyIDs {
		placeholders[i] = "$" + strconv.Itoa(i+1)
		args[i] = id
	}

	query := `SELECT id, company_id, certification_type_id, status, issued_at, expires_at, reference_number,
	                  evidence_source, recorded_at, document_path, document_sha256, document_size_bytes,
	                  verified_at
	          FROM company_certifications
	          WHERE company_id IN (` + strings.Join(placeholders, ",") + `)`

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var records []compliance.CertRecord
	details := map[[2]int]certAssessmentDetail{}
	for rows.Next() {
		var id int
		var rec compliance.CertRecord
		var status, referenceNumber string
		var issuedAt, expiresAt sql.NullTime
		var documentPath, documentSHA256 sql.NullString
		var documentSizeBytes sql.NullInt64
		var verifiedAt sql.NullTime
		if err := rows.Scan(
			&id, &rec.CompanyID, &rec.CertificationTypeID, &status, &issuedAt, &expiresAt, &referenceNumber,
			&rec.EvidenceSource, &rec.RecordedAt, &documentPath, &documentSHA256, &documentSizeBytes,
			&verifiedAt,
		); err != nil {
			return nil, nil, err
		}
		rec.Held = status == "held"

		detail := certAssessmentDetail{ID: id, ReferenceNumber: referenceNumber}
		if issuedAt.Valid {
			t := issuedAt.Time
			rec.IssuedAt = &t
			s := t.Format(dateLayout)
			detail.IssuedAt = &s
		}
		if expiresAt.Valid {
			t := expiresAt.Time
			rec.ExpiresAt = &t
		}
		if documentPath.Valid {
			detail.HasDocument = true
			rec.HasDocument = true
			if documentSHA256.Valid {
				detail.DocumentSHA256 = &documentSHA256.String
			}
			if documentSizeBytes.Valid {
				detail.DocumentSizeBytes = &documentSizeBytes.Int64
			}
		}
		if verifiedAt.Valid {
			t := verifiedAt.Time
			rec.VerifiedAt = &t
			detail.Verified = true
			s := t.Format(time.RFC3339)
			detail.VerifiedAt = &s
		}

		records = append(records, rec)
		details[[2]int{rec.CompanyID, rec.CertificationTypeID}] = detail
	}
	return records, details, rows.Err()
}

// laneIDFromRiskAssessmentPath extracts {id} from
// "/api/lanes/{id}/risk-assessment".
func laneIDFromRiskAssessmentPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[1] != "risk-assessment" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}
