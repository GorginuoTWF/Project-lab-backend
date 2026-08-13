package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

type Product struct {
	ID                           int    `json:"id"`
	Name                         string `json:"name"`
	RequiredCertificationTypeIDs []int  `json:"required_certification_type_ids"`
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
		reqIDs, err := requirementIDsForProduct(products[i].ID)
		if err != nil {
			serverError(w, "listProducts requirements", err)
			return
		}
		products[i].RequiredCertificationTypeIDs = reqIDs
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
	if err := syncProductRequirements(p.ID, p.RequiredCertificationTypeIDs); err != nil {
		serverError(w, "createProduct requirements", err)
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
	reqIDs, err := requirementIDsForProduct(p.ID)
	if err != nil {
		serverError(w, "getProduct requirements", err)
		return
	}
	p.RequiredCertificationTypeIDs = reqIDs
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
	if err := syncProductRequirements(id, p.RequiredCertificationTypeIDs); err != nil {
		serverError(w, "updateProduct requirements", err)
		return
	}
	p.ID = id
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

func requirementIDsForProduct(productID int) ([]int, error) {
	rows, err := db.Query("SELECT certification_type_id FROM product_requirements WHERE product_id=$1 ORDER BY certification_type_id", productID)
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

// syncProductRequirements replaces the full set of required certification
// types for a product — same delete-then-reinsert pattern as the rest of
// this codebase uses for other many-to-many relationships, rather than
// diffing individual rows.
func syncProductRequirements(productID int, certificationTypeIDs []int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM product_requirements WHERE product_id=$1", productID); err != nil {
		tx.Rollback()
		return err
	}
	for _, ctID := range certificationTypeIDs {
		if _, err := tx.Exec(
			"INSERT INTO product_requirements(product_id, certification_type_id) VALUES($1, $2)",
			productID, ctID,
		); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
