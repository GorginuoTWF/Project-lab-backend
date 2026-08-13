package main

import (
	"database/sql"
	"encoding/json"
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
}

type riskAssessmentSummary struct {
	CountByStatus     map[string]int `json:"count_by_status"`
	WorstStopSequence *int           `json:"worst_stop_sequence"`
	WorstStatus       string         `json:"worst_status"`
	UnknownCount      int            `json:"unknown_count"`
	TotalCells        int            `json:"total_cells"`
}

type riskAssessmentResponse struct {
	LaneID                 int                   `json:"lane_id"`
	ProductID              *int                  `json:"product_id"`
	ExpiringSoonWindowDays int                   `json:"expiring_soon_window_days"`
	Cells                  []riskAssessmentCell  `json:"cells"`
	Summary                riskAssessmentSummary `json:"summary"`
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

	lane, err := loadLaneForAssessment(laneID, userID)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Lane not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLaneRiskAssessment load lane", err)
		return
	}

	stops, companyNames, err := loadLaneStopsForAssessment(laneID)
	if err != nil {
		serverError(w, "getLaneRiskAssessment load stops", err)
		return
	}

	var requirements []compliance.Requirement
	certTypes := map[int]certTypeInfo{}
	if lane.ProductID != nil {
		requirements, certTypes, err = loadRequirementsForAssessment(*lane.ProductID)
		if err != nil {
			serverError(w, "getLaneRiskAssessment load requirements", err)
			return
		}
	}

	companyIDs := make([]int, 0, len(stops))
	for _, s := range stops {
		companyIDs = append(companyIDs, s.CompanyID)
	}
	records, certDetails, err := loadCertRecordsForAssessment(companyIDs)
	if err != nil {
		serverError(w, "getLaneRiskAssessment load records", err)
		return
	}

	departure, err := time.Parse(dateLayout, lane.PlannedDepartureDate)
	if err != nil {
		serverError(w, "getLaneRiskAssessment parse departure", err)
		return
	}

	result := compliance.AssessLane(stops, requirements, records, departure, time.Duration(windowDays)*24*time.Hour)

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
		}

		cells = append(cells, cell)
	}

	countByStatus := make(map[string]int, len(result.Summary.CountByStatus))
	for status, count := range result.Summary.CountByStatus {
		countByStatus[string(status)] = count
	}

	json.NewEncoder(w).Encode(riskAssessmentResponse{
		LaneID:                 laneID,
		ProductID:              lane.ProductID,
		ExpiringSoonWindowDays: windowDays,
		Cells:                  cells,
		Summary: riskAssessmentSummary{
			CountByStatus:     countByStatus,
			WorstStopSequence: result.Summary.WorstStopSequence,
			WorstStatus:       string(result.Summary.WorstStatus),
			UnknownCount:      result.Summary.UnknownCount,
			TotalCells:        result.Summary.TotalCells,
		},
	})
}

func loadLaneForAssessment(laneID, userID int) (Lane, error) {
	row := db.QueryRow("SELECT id, owner_id, product_id, planned_departure_date FROM lanes WHERE id=$1 AND owner_id=$2", laneID, userID)
	return scanLane(row)
}

func loadLaneStopsForAssessment(laneID int) ([]compliance.Stop, map[int]string, error) {
	rows, err := db.Query(`
		SELECT ls.sequence, ls.company_id, ls.expected_arrival, c.name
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
		var expectedArrival sql.NullTime
		var name string
		if err := rows.Scan(&sequence, &companyID, &expectedArrival, &name); err != nil {
			return nil, nil, err
		}
		stop := compliance.Stop{Sequence: sequence, CompanyID: companyID}
		if expectedArrival.Valid {
			t := expectedArrival.Time
			stop.ExpectedArrival = &t
		}
		stops = append(stops, stop)
		names[companyID] = name
	}
	return stops, names, rows.Err()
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
		SELECT ct.id, ct.code, ct.name, ct.issuing_body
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
		if err := rows.Scan(&id, &ct.Code, &ct.Name, &ct.IssuingBody); err != nil {
			return nil, nil, err
		}
		reqs = append(reqs, compliance.Requirement{CertificationTypeID: id})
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
	                  evidence_source, recorded_at, document_path, document_sha256, document_size_bytes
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
		if err := rows.Scan(
			&id, &rec.CompanyID, &rec.CertificationTypeID, &status, &issuedAt, &expiresAt, &referenceNumber,
			&rec.EvidenceSource, &rec.RecordedAt, &documentPath, &documentSHA256, &documentSizeBytes,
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
			if documentSHA256.Valid {
				detail.DocumentSHA256 = &documentSHA256.String
			}
			if documentSizeBytes.Valid {
				detail.DocumentSizeBytes = &documentSizeBytes.Int64
			}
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
