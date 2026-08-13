package main

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

// evidenceRoot is the single directory both document storage locations live
// under: demo-evidence/ (committed — the five generated SAMPLE
// certificates, see migrations/0012) and evidence-storage/ (gitignored —
// where anything genuinely uploaded through the app would land). Every
// document_path in the DB is stored relative to this root, never as an
// absolute path, so the root can move between environments without a data
// migration.
func evidenceRoot() string {
	return getEnv("EVIDENCE_ROOT", ".")
}

// resolveEvidencePath joins the configured root with a DB-supplied relative
// path and verifies the result is still inside that root. This is the path
// traversal guard: document_path is meant to always be a clean relative
// path like "demo-evidence/gdp-valid-sample.pdf", but a value like
// "../../../../etc/passwd" (whether from a bug elsewhere or a compromised
// row) must not be able to walk the served file outside evidenceRoot.
func resolveEvidencePath(relPath string) (string, error) {
	root, err := filepath.Abs(evidenceRoot())
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(filepath.Join(root, relPath))
	if err != nil {
		return "", err
	}
	rootWithSep := root + string(filepath.Separator)
	if candidate != root && !strings.HasPrefix(candidate, rootWithSep) {
		return "", errPathEscapesRoot
	}
	return candidate, nil
}

var errPathEscapesRoot = &pathEscapeError{}

type pathEscapeError struct{}

func (*pathEscapeError) Error() string { return "resolved path escapes the evidence root" }

// serveCertificationDocument streams the file attached to a
// company_certifications row, or a clear 404 when the record has no
// document — a case Stage 3's UI panel is expected to explain rather than
// show as a generic error (a missing GET here is not necessarily a bug: it
// is either "nobody uploaded anything for this record" or "the id doesn't
// exist", both plain 404s from the client's point of view).
func serveCertificationDocument(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/company-certifications/"), "/document")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}

	var documentPath, mimeType sql.NullString
	err = db.QueryRow(
		`SELECT document_path, document_mime_type FROM company_certifications WHERE id=$1`, id,
	).Scan(&documentPath, &mimeType)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Company certification not found", http.StatusNotFound)
			return
		}
		serverError(w, "serveCertificationDocument query", err)
		return
	}
	if !documentPath.Valid {
		http.Error(w, "No document is on file for this certification record", http.StatusNotFound)
		return
	}

	fullPath, err := resolveEvidencePath(documentPath.String)
	if err != nil {
		serverError(w, "serveCertificationDocument resolveEvidencePath", err)
		return
	}

	if mimeType.Valid {
		w.Header().Set("Content-Type", mimeType.String)
	}
	http.ServeFile(w, r, fullPath)
}
