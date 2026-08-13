package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// Companies, certification types, products, and certification confirmation
// records have no owner column — per the schema (migrations/0002-0006),
// they're a shared reference catalog any authenticated user can read and
// maintain, the same way the built-in `users` CRUD already worked before
// this feature. Only `lanes`/`lane_stops` are owner-scoped (see lanes.go).

var companyRoles = map[string]bool{
	"manufacturer": true,
	"warehouse":    true,
	"carrier":      true,
	"distributor":  true,
}

type Company struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Role    string `json:"role"`
}

func listCompanies(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, err := db.Query("SELECT id, name, country, role FROM companies ORDER BY name")
	if err != nil {
		serverError(w, "listCompanies query", err)
		return
	}
	defer rows.Close()

	companies := []Company{}
	for rows.Next() {
		var c Company
		if err := rows.Scan(&c.ID, &c.Name, &c.Country, &c.Role); err != nil {
			serverError(w, "listCompanies scan", err)
			return
		}
		companies = append(companies, c)
	}
	json.NewEncoder(w).Encode(companies)
}

func createCompany(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var c Company
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if err := validateCompany(c); err != "" {
		http.Error(w, err, http.StatusBadRequest)
		return
	}

	err := db.QueryRow(
		"INSERT INTO companies(name, country, role) VALUES($1, $2, $3) RETURNING id",
		c.Name, c.Country, c.Role,
	).Scan(&c.ID)
	if err != nil {
		serverError(w, "createCompany insert", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(c)
}

func getCompany(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/companies/")
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	var c Company
	err = db.QueryRow("SELECT id, name, country, role FROM companies WHERE id=$1", id).
		Scan(&c.ID, &c.Name, &c.Country, &c.Role)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Company not found", http.StatusNotFound)
			return
		}
		serverError(w, "getCompany query", err)
		return
	}
	json.NewEncoder(w).Encode(c)
}

func updateCompany(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/companies/")
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	var c Company
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if errMsg := validateCompany(c); errMsg != "" {
		http.Error(w, errMsg, http.StatusBadRequest)
		return
	}

	result, err := db.Exec(
		"UPDATE companies SET name=$1, country=$2, role=$3 WHERE id=$4",
		c.Name, c.Country, c.Role, id,
	)
	if err != nil {
		serverError(w, "updateCompany exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Company not found", http.StatusNotFound)
		return
	}
	c.ID = id
	json.NewEncoder(w).Encode(c)
}

func deleteCompany(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/companies/")
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}
	result, err := db.Exec("DELETE FROM companies WHERE id=$1", id)
	if err != nil {
		serverError(w, "deleteCompany exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Company not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateCompany(c Company) string {
	if strings.TrimSpace(c.Name) == "" {
		return "Company name is required"
	}
	if strings.TrimSpace(c.Country) == "" {
		return "Company country is required"
	}
	if !companyRoles[c.Role] {
		return "Company role must be one of manufacturer, warehouse, carrier, distributor"
	}
	return ""
}

// parseIDFromPath extracts the trailing numeric id from a path like
// "/api/companies/42" given its known prefix. Shared by every {id}-scoped
// handler in this feature so the same trimming/parsing bug can't be
// introduced independently five times.
func parseIDFromPath(path, prefix string) (int, error) {
	idStr := strings.TrimPrefix(path, prefix)
	idStr = strings.TrimSuffix(idStr, "/")
	return strconv.Atoi(idStr)
}
