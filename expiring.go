package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"example/compliance"
)

const defaultExpiringDays = 30

// expiringCertification is one held-and-verified certification, currently
// valid, that will lapse within the requested window (or has already
// lapsed — see expiringResponse.Expired) — the wire shape for
// GET /api/expiring's expiring_soon/expired arrays.
type expiringCertification struct {
	CompanyID           int    `json:"company_id"`
	CompanyName         string `json:"company_name"`
	CertificationTypeID int    `json:"certification_type_id"`
	CertificationCode   string `json:"certification_code"`
	CertificationName   string `json:"certification_name"`
	IssuingBody         string `json:"issuing_body"`
	ExpiresAt           string `json:"expires_at"`
	ReferenceNumber     string `json:"reference_number"`
	Reason              string `json:"reason"`
	// AffectedLaneIDs (Blok 3 item 2): the caller's OWN lanes this company
	// touches, as a stop or a leg carrier — never another user's lanes,
	// same ownership boundary the query itself is already scoped by.
	AffectedLaneIDs []int `json:"affected_lane_ids"`
	// Status (round 4, Блок 2): "expiring_soon" or "expired" — which array
	// this entry is ALSO in, restated on the entry itself. Added so the
	// merged certificate-directory page (compliance-report, round 4) can
	// render one flat, filterable table with a status column instead of
	// needing two arrays plus positional bucket knowledge to know which
	// status a row has.
	Status string `json:"status"`
	// HasDocument (round 4, Блок 2): the certificate-directory page's
	// "document presence" column. Computed from the same document_path
	// this handler already selects for compliance.CertRecord.HasDocument —
	// just exposed on the wire now instead of only feeding the internal
	// assessment.
	HasDocument bool `json:"has_document"`
}

// unknownOrNotHeldEntry (Blok 3 item 3): "a real gap, distinct from
// 'expiring'" — a required certification this company either has no
// record of at all, or has explicitly confirmed it does NOT hold, on one
// of the caller's own lanes right now. Reuses computeLaneRiskAssessment
// (the exact same function GET .../risk-assessment calls) rather than
// re-deriving requirement matching a second time.
type unknownOrNotHeldEntry struct {
	LaneID            int    `json:"lane_id"`
	StopSequence      *int   `json:"stop_sequence"`
	LegSequence       *int   `json:"leg_sequence"`
	CompanyName       string `json:"company_name"`
	CertificationCode string `json:"certification_code"`
	Status            string `json:"status"` // "unknown" | "not_held"
	Reason            string `json:"reason"`
}

type expiringResponse struct {
	ExpiringSoon     []expiringCertification `json:"expiring_soon"`
	Expired          []expiringCertification `json:"expired"`
	UnknownOrNotHeld []unknownOrNotHeldEntry `json:"unknown_or_not_held"`
}

// getExpiringCertifications answers "what's expiring (or already expired),
// and what's simply unknown/not-held, across MY lanes in the next N days"
// (Этап 4, extended Блок 1 round 3) — scoped to companies actually touched
// by the caller's own lanes, the same ownership boundary every other
// lane-derived resource in this app uses. Reuses
// compliance.AssessRecordStatus / computeLaneRiskAssessment — the exact
// same rules GET .../risk-assessment applies — just assessed against today
// instead of an arrival date, so "expiring soon"/"expired" mean the same
// thing in both places rather than being separately invented.
func getExpiringCertifications(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	days := defaultExpiringDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 365 {
			http.Error(w, "days must be an integer between 1 and 365", http.StatusBadRequest)
			return
		}
		days = parsed
	}

	rows, err := db.Query(`
		SELECT cc.company_id, c.name, cc.certification_type_id, ct.code, ct.name, ct.issuing_body,
		       cc.expires_at, cc.reference_number, cc.status, cc.document_path, cc.verified_at
		FROM company_certifications cc
		JOIN companies c ON c.id = cc.company_id
		JOIN certification_types ct ON ct.id = cc.certification_type_id
		WHERE cc.company_id IN (
			SELECT company_id FROM lane_stops WHERE lane_id IN (SELECT id FROM lanes WHERE owner_id=$1)
			UNION
			SELECT carrier_company_id FROM lane_legs
			WHERE lane_id IN (SELECT id FROM lanes WHERE owner_id=$1) AND carrier_company_id IS NOT NULL
		)`,
		userID,
	)
	if err != nil {
		serverError(w, "getExpiringCertifications query", err)
		return
	}
	defer rows.Close()

	today := time.Now().UTC().Truncate(24 * time.Hour)
	window := time.Duration(days) * 24 * time.Hour

	expiringSoon := []expiringCertification{}
	expired := []expiringCertification{}
	for rows.Next() {
		var rec compliance.CertRecord
		var companyName, certCode, certName, issuingBody, status, referenceNumber string
		var expiresAt, verifiedAt sql.NullTime
		var documentPath sql.NullString
		if err := rows.Scan(
			&rec.CompanyID, &companyName, &rec.CertificationTypeID, &certCode, &certName, &issuingBody,
			&expiresAt, &referenceNumber, &status, &documentPath, &verifiedAt,
		); err != nil {
			serverError(w, "getExpiringCertifications scan", err)
			return
		}
		rec.Held = status == "held"
		if expiresAt.Valid {
			t := expiresAt.Time
			rec.ExpiresAt = &t
		}
		rec.HasDocument = documentPath.Valid
		if verifiedAt.Valid {
			t := verifiedAt.Time
			rec.VerifiedAt = &t
		}

		recStatus, reason := compliance.AssessRecordStatus(rec, today, window)
		if recStatus != compliance.StatusExpiringSoon && recStatus != compliance.StatusExpired {
			continue
		}

		expiresAtStr := ""
		if rec.ExpiresAt != nil {
			expiresAtStr = rec.ExpiresAt.Format(dateLayout)
		}
		affectedLaneIDs, err := ownedLaneIDsTouchingCompany(rec.CompanyID, userID)
		if err != nil {
			serverError(w, "getExpiringCertifications affected lanes", err)
			return
		}
		entry := expiringCertification{
			CompanyID:           rec.CompanyID,
			CompanyName:         companyName,
			CertificationTypeID: rec.CertificationTypeID,
			CertificationCode:   certCode,
			CertificationName:   certName,
			IssuingBody:         issuingBody,
			ExpiresAt:           expiresAtStr,
			ReferenceNumber:     referenceNumber,
			Reason:              reason,
			AffectedLaneIDs:     affectedLaneIDs,
			Status:              string(recStatus),
			HasDocument:         rec.HasDocument,
		}
		if recStatus == compliance.StatusExpiringSoon {
			expiringSoon = append(expiringSoon, entry)
		} else {
			expired = append(expired, entry)
		}
	}
	if err := rows.Err(); err != nil {
		serverError(w, "getExpiringCertifications rows", err)
		return
	}

	unknownOrNotHeld, err := unknownOrNotHeldAcrossOwnedLanes(userID, days)
	if err != nil {
		serverError(w, "getExpiringCertifications unknown/not_held", err)
		return
	}

	json.NewEncoder(w).Encode(expiringResponse{
		ExpiringSoon:     expiringSoon,
		Expired:          expired,
		UnknownOrNotHeld: unknownOrNotHeld,
	})
}

// ownedLaneIDsTouchingCompany returns every lane id (owned by userID) that
// has companyID as a stop or as a leg's carrier — the "affected routes"
// column (Blok 3 item 2).
func ownedLaneIDsTouchingCompany(companyID, userID int) ([]int, error) {
	rows, err := db.Query(`
		SELECT DISTINCT lane_id FROM (
			SELECT ls.lane_id FROM lane_stops ls
			JOIN lanes l ON l.id = ls.lane_id
			WHERE ls.company_id=$1 AND l.owner_id=$2
			UNION
			SELECT ll.lane_id FROM lane_legs ll
			JOIN lanes l ON l.id = ll.lane_id
			WHERE ll.carrier_company_id=$1 AND l.owner_id=$2
		) affected
		ORDER BY lane_id`,
		companyID, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// unknownOrNotHeldAcrossOwnedLanes evaluates every one of the caller's own
// lanes that has a product picked, via the exact same
// computeLaneRiskAssessment GET .../risk-assessment calls, and collects
// every cell/leg cell whose CURRENT status is unknown or not_held — real
// facts computed by the one implementation of the compliance rules, not a
// second one invented for this endpoint.
func unknownOrNotHeldAcrossOwnedLanes(userID, windowDays int) ([]unknownOrNotHeldEntry, error) {
	rows, err := db.Query("SELECT id FROM lanes WHERE owner_id=$1 AND product_id IS NOT NULL", userID)
	if err != nil {
		return nil, err
	}
	var laneIDs []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		laneIDs = append(laneIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	entries := []unknownOrNotHeldEntry{}
	for _, laneID := range laneIDs {
		assessment, err := computeLaneRiskAssessment(laneID, userID, windowDays)
		if err != nil {
			continue // a lane that fails to assess (e.g. concurrently deleted) is skipped, not a hard error for the whole portfolio view
		}
		for _, c := range assessment.Cells {
			if c.Status != "unknown" && c.Status != "not_held" {
				continue
			}
			seq := c.StopSequence
			entries = append(entries, unknownOrNotHeldEntry{
				LaneID: laneID, StopSequence: &seq, CompanyName: c.CompanyName,
				CertificationCode: c.CertificationCode, Status: c.Status, Reason: c.Reason,
			})
		}
		for _, c := range assessment.LegCells {
			if c.Status != "unknown" && c.Status != "not_held" {
				continue
			}
			seq := c.LegSequence
			carrierName := "no carrier assigned"
			if c.CarrierCompanyName != nil {
				carrierName = *c.CarrierCompanyName
			}
			entries = append(entries, unknownOrNotHeldEntry{
				LaneID: laneID, LegSequence: &seq, CompanyName: carrierName,
				CertificationCode: c.CertificationCode, Status: c.Status, Reason: c.Reason,
			})
		}
	}
	return entries, nil
}
