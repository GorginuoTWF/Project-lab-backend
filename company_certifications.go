package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type CompanyCertification struct {
	ID                  int     `json:"id"`
	CompanyID           int     `json:"company_id"`
	CertificationTypeID int     `json:"certification_type_id"`
	Status              string  `json:"status"` // "held" | "not_held"
	IssuedAt            *string `json:"issued_at"`
	ExpiresAt           *string `json:"expires_at"`
	ReferenceNumber     string  `json:"reference_number"`
	EvidenceSource      string  `json:"evidence_source"`
	RecordedBy          *int    `json:"recorded_by"`
	RecordedAt          string  `json:"recorded_at"`
}

const dateLayout = "2006-01-02"

// listCompanyCertifications supports an optional ?company_id= filter,
// since the natural use is "show me everything on file for this company".
func listCompanyCertifications(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := `SELECT id, company_id, certification_type_id, status, issued_at, expires_at,
	                  reference_number, evidence_source, recorded_by, recorded_at
	           FROM company_certifications`
	var args []any
	if companyIDStr := r.URL.Query().Get("company_id"); companyIDStr != "" {
		companyID, err := strconv.Atoi(companyIDStr)
		if err != nil {
			http.Error(w, "Invalid company_id", http.StatusBadRequest)
			return
		}
		query += " WHERE company_id=$1"
		args = append(args, companyID)
	}
	query += " ORDER BY id"

	rows, err := db.Query(query, args...)
	if err != nil {
		serverError(w, "listCompanyCertifications query", err)
		return
	}
	defer rows.Close()

	records := []CompanyCertification{}
	for rows.Next() {
		cc, err := scanCompanyCertification(rows)
		if err != nil {
			serverError(w, "listCompanyCertifications scan", err)
			return
		}
		records = append(records, cc)
	}
	json.NewEncoder(w).Encode(records)
}

func createCompanyCertification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var cc CompanyCertification
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if errMsg := validateCompanyCertification(&cc); errMsg != "" {
		http.Error(w, errMsg, http.StatusBadRequest)
		return
	}

	userID, _ := r.Context().Value(userIDContextKey).(int)

	err := db.QueryRow(`
		INSERT INTO company_certifications
			(company_id, certification_type_id, status, issued_at, expires_at, reference_number, evidence_source, recorded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, recorded_at`,
		cc.CompanyID, cc.CertificationTypeID, cc.Status, cc.IssuedAt, cc.ExpiresAt, cc.ReferenceNumber, cc.EvidenceSource, userID,
	).Scan(&cc.ID, &cc.RecordedAt)
	if err != nil {
		serverError(w, "createCompanyCertification insert", err)
		return
	}
	cc.RecordedBy = &userID
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(cc)
}

func getCompanyCertification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/company-certifications/")
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}

	row := db.QueryRow(`SELECT id, company_id, certification_type_id, status, issued_at, expires_at,
	                            reference_number, evidence_source, recorded_by, recorded_at
	                     FROM company_certifications WHERE id=$1`, id)
	cc, err := scanCompanyCertification(row)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Company certification not found", http.StatusNotFound)
			return
		}
		serverError(w, "getCompanyCertification query", err)
		return
	}
	json.NewEncoder(w).Encode(cc)
}

func updateCompanyCertification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/company-certifications/")
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}

	var cc CompanyCertification
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if errMsg := validateCompanyCertification(&cc); errMsg != "" {
		http.Error(w, errMsg, http.StatusBadRequest)
		return
	}

	result, err := db.Exec(`
		UPDATE company_certifications
		SET company_id=$1, certification_type_id=$2, status=$3, issued_at=$4, expires_at=$5,
		    reference_number=$6, evidence_source=$7
		WHERE id=$8`,
		cc.CompanyID, cc.CertificationTypeID, cc.Status, cc.IssuedAt, cc.ExpiresAt, cc.ReferenceNumber, cc.EvidenceSource, id,
	)
	if err != nil {
		serverError(w, "updateCompanyCertification exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Company certification not found", http.StatusNotFound)
		return
	}
	cc.ID = id
	json.NewEncoder(w).Encode(cc)
}

func deleteCompanyCertification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/company-certifications/")
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}
	result, err := db.Exec("DELETE FROM company_certifications WHERE id=$1", id)
	if err != nil {
		serverError(w, "deleteCompanyCertification exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Company certification not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateCompanyCertification(cc *CompanyCertification) string {
	if cc.CompanyID == 0 {
		return "company_id is required"
	}
	if cc.CertificationTypeID == 0 {
		return "certification_type_id is required"
	}
	if cc.Status == "" {
		cc.Status = "held"
	}
	if cc.Status != "held" && cc.Status != "not_held" {
		return "status must be 'held' or 'not_held'"
	}
	if cc.IssuedAt != nil {
		if _, err := time.Parse(dateLayout, *cc.IssuedAt); err != nil {
			return "issued_at must be YYYY-MM-DD"
		}
	}
	if cc.ExpiresAt != nil {
		if _, err := time.Parse(dateLayout, *cc.ExpiresAt); err != nil {
			return "expires_at must be YYYY-MM-DD"
		}
	}
	return ""
}

// rowScanner covers both *sql.Row (QueryRow) and *sql.Rows (Query) so
// scanCompanyCertification isn't duplicated for the single-row and
// multi-row call sites.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanCompanyCertification reads issued_at/expires_at/recorded_by through
// their nullable sql.Null* equivalents — Postgres DATE columns come back
// as time.Time, which Scan cannot assign directly into a *string, and
// recorded_by can genuinely be NULL for seed data. Everything is then
// converted into the JSON-facing *string/*int shape.
func scanCompanyCertification(row rowScanner) (CompanyCertification, error) {
	var cc CompanyCertification
	var issuedAt, expiresAt sql.NullTime
	var recordedBy sql.NullInt64
	var recordedAt time.Time

	err := row.Scan(
		&cc.ID, &cc.CompanyID, &cc.CertificationTypeID, &cc.Status,
		&issuedAt, &expiresAt, &cc.ReferenceNumber, &cc.EvidenceSource,
		&recordedBy, &recordedAt,
	)
	if err != nil {
		return CompanyCertification{}, err
	}

	if issuedAt.Valid {
		s := issuedAt.Time.Format(dateLayout)
		cc.IssuedAt = &s
	}
	if expiresAt.Valid {
		s := expiresAt.Time.Format(dateLayout)
		cc.ExpiresAt = &s
	}
	if recordedBy.Valid {
		id := int(recordedBy.Int64)
		cc.RecordedBy = &id
	}
	cc.RecordedAt = recordedAt.Format(time.RFC3339)
	return cc, nil
}
