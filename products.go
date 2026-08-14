package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

// ProductRequirement is one product_requirements row. AppliesTo is "stop",
// "leg", or "both" (see migrations/0015); TransportMode, when non-empty,
// further restricts a leg-scoped requirement to legs using that exact
// transport mode (e.g. an air-cargo-specific certification that a ground
// leg is never checked against).
type ProductRequirement struct {
	CertificationTypeID int    `json:"certification_type_id"`
	AppliesTo           string `json:"applies_to"`
	TransportMode       string `json:"transport_mode"`
}

type Product struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// RequiredCertificationTypeIDs is a derived convenience view of
	// Requirements (every requirement's CertificationTypeID, regardless of
	// scope) — kept for existing callers that only ever needed "which
	// certification types this product requires" without caring where
	// they apply. New code should prefer Requirements.
	RequiredCertificationTypeIDs []int                `json:"required_certification_type_ids"`
	Requirements                 []ProductRequirement `json:"requirements"`
}

func listProducts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, err := db.Query("SELECT id, name FROM products ORDER BY name")
	if err != nil {
		serverError(w, "listProducts query", err)
		return
	}
	defer rows.Close()

	products := []Product{}
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			serverError(w, "listProducts scan", err)
			return
		}
		products = append(products, p)
	}
	rows.Close()

	for i := range products {
		if err := loadRequirementsInto(&products[i]); err != nil {
			serverError(w, "listProducts requirements", err)
			return
		}
	}
	json.NewEncoder(w).Encode(products)
}

func createProduct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var p Product
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(p.Name) == "" {
		http.Error(w, "Product name is required", http.StatusBadRequest)
		return
	}

	err := db.QueryRow("INSERT INTO products(name) VALUES($1) RETURNING id", p.Name).Scan(&p.ID)
	if err != nil {
		serverError(w, "createProduct insert", err)
		return
	}
	if err := syncProductRequirements(p.ID, normalizeRequirements(p)); err != nil {
		serverError(w, "createProduct requirements", err)
		return
	}
	if err := loadRequirementsInto(&p); err != nil {
		serverError(w, "createProduct reload requirements", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(p)
}

func getProduct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/products/")
	if err != nil {
		http.Error(w, "Invalid product ID", http.StatusBadRequest)
		return
	}

	var p Product
	err = db.QueryRow("SELECT id, name FROM products WHERE id=$1", id).Scan(&p.ID, &p.Name)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Product not found", http.StatusNotFound)
			return
		}
		serverError(w, "getProduct query", err)
		return
	}
	if err := loadRequirementsInto(&p); err != nil {
		serverError(w, "getProduct requirements", err)
		return
	}
	json.NewEncoder(w).Encode(p)
}

func updateProduct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/products/")
	if err != nil {
		http.Error(w, "Invalid product ID", http.StatusBadRequest)
		return
	}

	var p Product
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(p.Name) == "" {
		http.Error(w, "Product name is required", http.StatusBadRequest)
		return
	}

	result, err := db.Exec("UPDATE products SET name=$1 WHERE id=$2", p.Name, id)
	if err != nil {
		serverError(w, "updateProduct exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Product not found", http.StatusNotFound)
		return
	}
	if err := syncProductRequirements(id, normalizeRequirements(p)); err != nil {
		serverError(w, "updateProduct requirements", err)
		return
	}
	p.ID = id
	if err := loadRequirementsInto(&p); err != nil {
		serverError(w, "updateProduct reload requirements", err)
		return
	}
	json.NewEncoder(w).Encode(p)
}

func deleteProduct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	id, err := parseIDFromPath(r.URL.Path, "/api/products/")
	if err != nil {
		http.Error(w, "Invalid product ID", http.StatusBadRequest)
		return
	}
	result, err := db.Exec("DELETE FROM products WHERE id=$1", id)
	if err != nil {
		serverError(w, "deleteProduct exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Product not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// loadRequirementsInto populates both p.Requirements and the derived
// p.RequiredCertificationTypeIDs from the database.
func loadRequirementsInto(p *Product) error {
	reqs, err := requirementsForProduct(p.ID)
	if err != nil {
		return err
	}
	p.Requirements = reqs
	ids := make([]int, len(reqs))
	for i, req := range reqs {
		ids[i] = req.CertificationTypeID
	}
	p.RequiredCertificationTypeIDs = ids
	return nil
}

func requirementsForProduct(productID int) ([]ProductRequirement, error) {
	rows, err := db.Query(
		"SELECT certification_type_id, applies_to, transport_mode FROM product_requirements WHERE product_id=$1 ORDER BY certification_type_id",
		productID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reqs := []ProductRequirement{}
	for rows.Next() {
		var req ProductRequirement
		if err := rows.Scan(&req.CertificationTypeID, &req.AppliesTo, &req.TransportMode); err != nil {
			return nil, err
		}
		reqs = append(reqs, req)
	}
	return reqs, rows.Err()
}

// normalizeRequirements fills in Requirements from the legacy
// RequiredCertificationTypeIDs list when a caller only sent that (every
// pre-existing caller of createProduct/updateProduct) — synthesized
// requirements default to AppliesTo="stop" with no transport_mode
// restriction, i.e. exactly today's behavior. A caller sending
// Requirements explicitly always wins.
func normalizeRequirements(p Product) []ProductRequirement {
	if len(p.Requirements) > 0 {
		return p.Requirements
	}
	reqs := make([]ProductRequirement, 0, len(p.RequiredCertificationTypeIDs))
	for _, ctID := range p.RequiredCertificationTypeIDs {
		reqs = append(reqs, ProductRequirement{CertificationTypeID: ctID, AppliesTo: "stop"})
	}
	return reqs
}

// syncProductRequirements replaces the full set of requirements for a
// product — same delete-then-reinsert pattern as the rest of this
// codebase uses for other many-to-many relationships, rather than
// diffing individual rows.
func syncProductRequirements(productID int, requirements []ProductRequirement) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID); err != nil {
		tx.Rollback()
		return err
	}
	for _, req := range requirements {
		appliesTo := req.AppliesTo
		if appliesTo == "" {
			appliesTo = "stop"
		}
		if _, err := tx.Exec(
			"INSERT INTO product_requirements(product_id, certification_type_id, applies_to, transport_mode) VALUES($1, $2, $3, $4)",
			productID, req.CertificationTypeID, appliesTo, req.TransportMode,
		); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
