package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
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

	// Document fields are all-or-nothing (see migration 0011): either every
	// one of them is set, or the record has no attached file at all. The
	// DB never holds file bytes, only this metadata — see
	// certificate_documents.go for how document_path is resolved to an
	// actual file on disk. HasDocument is a convenience flag for callers
	// (the frontend detail panel, the lane-card summary in Stage 4) that
	// don't need the raw path/checksum, just "is there something to open".
	DocumentMimeType   *string `json:"document_mime_type"`
	DocumentSizeBytes  *int64  `json:"document_size_bytes"`
	DocumentSHA256     *string `json:"document_sha256"`
	DocumentUploadedBy *int    `json:"document_uploaded_by"`
	DocumentUploadedAt *string `json:"document_uploaded_at"`
	HasDocument        bool    `json:"has_document"`

	// VerifiedBy/VerifiedAt are stamped only by verifyCompanyCertification
	// (POST .../verify), never accepted from createCompanyCertification or
	// updateCompanyCertification's request body — their INSERT/UPDATE
	// statements simply never reference these two fields, the same way
	// RecordedBy is taken from the session rather than the body. Until
	// verified, compliance/engine.go treats a held record as unknown
	// regardless of dates — see CertRecord.VerifiedAt.
	VerifiedBy *int    `json:"verified_by"`
	VerifiedAt *string `json:"verified_at"`
}

const dateLayout = "2006-01-02"

// listCompanyCertifications supports an optional ?company_id= filter,
// since the natural use is "show me everything on file for this company".
func listCompanyCertifications(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := `SELECT id, company_id, certification_type_id, status, issued_at, expires_at,
	                  reference_number, evidence_source, recorded_by, recorded_at,
	                  document_path, document_mime_type, document_size_bytes, document_sha256,
	                  document_uploaded_by, document_uploaded_at, verified_by, verified_at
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
	                            reference_number, evidence_source, recorded_by, recorded_at,
	                            document_path, document_mime_type, document_size_bytes, document_sha256,
	                            document_uploaded_by, document_uploaded_at, verified_by, verified_at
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

// verifyCompanyCertification is the ONLY code path that ever sets
// verified_by/verified_at — always stamped from the session (the calling
// auditor_qa/admin, via requireRole) and the current time, never trusted
// from a request body, mirroring how recorded_by is set on creation.
//
// A document must already be attached before a record can be verified: an
// auditor confirming a record with nothing to check it against would just
// be a second unverified rubber stamp, not real evidence. This is a
// deliberate addition beyond the three-point baseline that was approved —
// it exists so the two hardening pieces (document required; verification
// required) actually reinforce each other instead of being two independent
// checkboxes an auditor could tick without ever looking at anything.
func verifyCompanyCertification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/company-certifications/"), "/verify")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}

	userID, _ := r.Context().Value(userIDContextKey).(int)

	var hasDocument bool
	err = db.QueryRow("SELECT document_path IS NOT NULL FROM company_certifications WHERE id=$1", id).Scan(&hasDocument)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Company certification not found", http.StatusNotFound)
			return
		}
		serverError(w, "verifyCompanyCertification lookup", err)
		return
	}
	if !hasDocument {
		http.Error(w, "Cannot verify a record with no evidence document attached", http.StatusBadRequest)
		return
	}

	row := db.QueryRow(`
		UPDATE company_certifications
		SET verified_by=$1, verified_at=now()
		WHERE id=$2
		RETURNING id, company_id, certification_type_id, status, issued_at, expires_at,
		          reference_number, evidence_source, recorded_by, recorded_at,
		          document_path, document_mime_type, document_size_bytes, document_sha256,
		          document_uploaded_by, document_uploaded_at, verified_by, verified_at`,
		userID, id,
	)
	cc, err := scanCompanyCertification(row)
	if err != nil {
		serverError(w, "verifyCompanyCertification scan", err)
		return
	}
	json.NewEncoder(w).Encode(cc)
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
	// documentPath is deliberately not exposed on the struct/JSON — the
	// frontend fetches the file through GET .../document rather than
	// being handed a server filesystem path. It's only scanned here to
	// derive HasDocument.
	var documentPath, documentMimeType, documentSHA256 sql.NullString
	var documentSizeBytes sql.NullInt64
	var documentUploadedBy sql.NullInt64
	var documentUploadedAt sql.NullTime
	var verifiedBy sql.NullInt64
	var verifiedAt sql.NullTime

	err := row.Scan(
		&cc.ID, &cc.CompanyID, &cc.CertificationTypeID, &cc.Status,
		&issuedAt, &expiresAt, &cc.ReferenceNumber, &cc.EvidenceSource,
		&recordedBy, &recordedAt,
		&documentPath, &documentMimeType, &documentSizeBytes, &documentSHA256,
		&documentUploadedBy, &documentUploadedAt,
		&verifiedBy, &verifiedAt,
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

	if documentPath.Valid {
		cc.HasDocument = true
		if documentMimeType.Valid {
			cc.DocumentMimeType = &documentMimeType.String
		}
		if documentSizeBytes.Valid {
			cc.DocumentSizeBytes = &documentSizeBytes.Int64
		}
		if documentSHA256.Valid {
			cc.DocumentSHA256 = &documentSHA256.String
		}
		if documentUploadedBy.Valid {
			id := int(documentUploadedBy.Int64)
			cc.DocumentUploadedBy = &id
		}
		if documentUploadedAt.Valid {
			s := documentUploadedAt.Time.Format(time.RFC3339)
			cc.DocumentUploadedAt = &s
		}
	}
	if verifiedBy.Valid {
		id := int(verifiedBy.Int64)
		cc.VerifiedBy = &id
	}
	if verifiedAt.Valid {
		s := verifiedAt.Time.Format(time.RFC3339)
		cc.VerifiedAt = &s
	}
	return cc, nil
}
