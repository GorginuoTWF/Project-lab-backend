package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

type CertificationType struct {
	ID          int    `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	IssuingBody string `json:"issuing_body"`
}

func listCertificationTypes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, err := db.Query("SELECT id, code, name, issuing_body FROM certification_types ORDER BY code")
	if err != nil {
		serverError(w, "listCertificationTypes query", err)
		return
	}
	defer rows.Close()

	types := []CertificationType{}
	for rows.Next() {
		var ct CertificationType
		if err := rows.Scan(&ct.ID, &ct.Code, &ct.Name, &ct.IssuingBody); err != nil {
			serverError(w, "listCertificationTypes scan", err)
			return
		}
		types = append(types, ct)
	}
	json.NewEncoder(w).Encode(types)
}

func createCertificationType(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var ct CertificationType
	if err := json.NewDecoder(r.Body).Decode(&ct); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ct.Code = strings.ToUpper(strings.TrimSpace(ct.Code))
	if ct.Code == "" {
		http.Error(w, "Certification code is required", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(ct.Name) == "" {
		http.Error(w, "Certification name is required", http.StatusBadRequest)
		return
	}

	err := db.QueryRow(
		"INSERT INTO certification_types(code, name, issuing_body) VALUES($1, $2, $3) RETURNING id",
		ct.Code, ct.Name, ct.IssuingBody,
	).Scan(&ct.ID)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "A certification type with this code already exists", http.StatusConflict)
			return
		}
		serverError(w, "createCertificationType insert", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(ct)
}

func getCertificationType(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/certification-types/")
	if err != nil {
		http.Error(w, "Invalid certification type ID", http.StatusBadRequest)
		return
	}

	var ct CertificationType
	err = db.QueryRow("SELECT id, code, name, issuing_body FROM certification_types WHERE id=$1", id).
		Scan(&ct.ID, &ct.Code, &ct.Name, &ct.IssuingBody)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Certification type not found", http.StatusNotFound)
			return
		}
		serverError(w, "getCertificationType query", err)
		return
	}
	json.NewEncoder(w).Encode(ct)
}

func updateCertificationType(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/certification-types/")
	if err != nil {
		http.Error(w, "Invalid certification type ID", http.StatusBadRequest)
		return
	}

	var ct CertificationType
	if err := json.NewDecoder(r.Body).Decode(&ct); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ct.Code = strings.ToUpper(strings.TrimSpace(ct.Code))
	if ct.Code == "" {
		http.Error(w, "Certification code is required", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(ct.Name) == "" {
		http.Error(w, "Certification name is required", http.StatusBadRequest)
		return
	}

	result, err := db.Exec(
		"UPDATE certification_types SET code=$1, name=$2, issuing_body=$3 WHERE id=$4",
		ct.Code, ct.Name, ct.IssuingBody, id,
	)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "A certification type with this code already exists", http.StatusConflict)
			return
		}
		serverError(w, "updateCertificationType exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Certification type not found", http.StatusNotFound)
		return
	}
	ct.ID = id
	json.NewEncoder(w).Encode(ct)
}

func deleteCertificationType(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/certification-types/")
	if err != nil {
		http.Error(w, "Invalid certification type ID", http.StatusBadRequest)
		return
	}
	result, err := db.Exec("DELETE FROM certification_types WHERE id=$1", id)
	if err != nil {
		serverError(w, "deleteCertificationType exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Certification type not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
