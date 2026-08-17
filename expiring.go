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
// valid, that will lapse within the requested window — the wire shape for
// GET /api/expiring.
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
}

// getExpiringCertifications answers "what's expiring across MY lanes in
// the next N days" (Этап 4) — scoped to companies actually touched by the
// caller's own lanes (as a stop or a leg's carrier), the same ownership
// boundary every other lane-derived resource in this app uses. Reuses
// compliance.AssessRecordStatus — the exact same held/document/
// verification/expiry rules GET .../risk-assessment applies against a
// stop's arrival date — just assessed against today instead, so "expiring
// soon" means the same thing in both places rather than being a second,
// separately-invented definition.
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

	results := []expiringCertification{}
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
		if recStatus != compliance.StatusExpiringSoon {
			continue
		}

		expiresAtStr := ""
		if rec.ExpiresAt != nil {
			expiresAtStr = rec.ExpiresAt.Format(dateLayout)
		}
		results = append(results, expiringCertification{
			CompanyID:           rec.CompanyID,
			CompanyName:         companyName,
			CertificationTypeID: rec.CertificationTypeID,
			CertificationCode:   certCode,
			CertificationName:   certName,
			IssuingBody:         issuingBody,
			ExpiresAt:           expiresAtStr,
			ReferenceNumber:     referenceNumber,
			Reason:              reason,
		})
	}
	json.NewEncoder(w).Encode(results)
}
