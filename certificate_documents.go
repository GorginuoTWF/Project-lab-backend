package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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

// maxUploadSizeBytes caps a single certificate document upload — generous
// for a scanned PDF certificate, small enough that a runaway/malicious
// upload can't fill the disk. Enforced via http.MaxBytesReader so an
// oversized body fails fast with a clear error instead of being read
// into memory first.
const maxUploadSizeBytes = 10 << 20 // 10 MiB

// pdfMagicBytes is the standard PDF file signature ("%PDF-", e.g.
// "%PDF-1.4"). Checked against the file's actual bytes — never the
// client-supplied Content-Type or filename extension, both of which are
// trivially spoofable — per the task's explicit "type is determined by
// signature, not by the client's header" requirement.
var pdfMagicBytes = []byte("%PDF-")

// uploadCertificationDocument handles multipart file uploads for an
// existing company_certifications row. It only ever touches the six
// document_* columns (see migration 0011's all-or-nothing constraint) —
// the certification's own status/dates/reference_number are set
// separately via the existing POST/PUT /api/company-certifications
// endpoints, called by the frontend before this one. Splitting it this
// way keeps "attach a file" and "record what the file says" as two
// independently reusable operations instead of one endpoint doing both.
//
// Replacing an existing document overwrites this row's metadata to point
// at the new file; the previous file is left on disk, unreferenced,
// rather than deleted. There is no version history — only "whatever the
// row currently points to" — a deliberate simplification (see Stage 4.6
// of PRODUCT_CATALOG_PROMPT.md) chosen so a mistaken replace doesn't
// destroy the prior evidence outright, without building a full version
// table for a case the task didn't ask for.
func uploadCertificationDocument(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/company-certifications/"), "/document")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid company certification ID", http.StatusBadRequest)
		return
	}

	var exists bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM company_certifications WHERE id=$1)", id).Scan(&exists); err != nil {
		serverError(w, "uploadCertificationDocument existence check", err)
		return
	}
	if !exists {
		http.Error(w, "Company certification not found", http.StatusNotFound)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSizeBytes)
	if err := r.ParseMultipartForm(maxUploadSizeBytes); err != nil {
		http.Error(w, "File is too large (max 10 MB) or the request is not a valid multipart upload", http.StatusRequestEntityTooLarge)
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, `Missing "file" field in the upload`, http.StatusBadRequest)
		return
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Could not read the uploaded file", http.StatusBadRequest)
		return
	}
	if len(content) == 0 {
		http.Error(w, "Uploaded file is empty", http.StatusBadRequest)
		return
	}

	// Signature check, not a Content-Type/extension check — the whole
	// point is that a client claiming "application/pdf" proves nothing.
	if !bytes.HasPrefix(content, pdfMagicBytes) {
		http.Error(w, "Only PDF files are accepted (file signature check failed)", http.StatusBadRequest)
		return
	}

	sum := sha256.Sum256(content)
	checksum := hex.EncodeToString(sum[:])

	// The stored filename is derived entirely from the file's own
	// content hash — the client's original filename is never used for
	// anything beyond this point (never trusted for a path, never even
	// recorded, since the checksum is the only identity that matters for
	// verifying the document later). Identical content re-uploaded to any
	// row lands on the same path, which is fine: overwriting a file with
	// byte-identical content is a no-op.
	storageDir := filepath.Join(evidenceRoot(), "evidence-storage")
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		serverError(w, "uploadCertificationDocument mkdir", err)
		return
	}
	relPath := filepath.ToSlash(filepath.Join("evidence-storage", checksum+".pdf"))
	fullPath, err := resolveEvidencePath(relPath)
	if err != nil {
		serverError(w, "uploadCertificationDocument resolveEvidencePath", err)
		return
	}
	// 0o644: readable, writable, never executable — this directory is
	// only ever read back through serveCertificationDocument's
	// http.ServeFile, never executed or interpreted by anything.
	if err := os.WriteFile(fullPath, content, 0o644); err != nil {
		serverError(w, "uploadCertificationDocument write file", err)
		return
	}

	_, err = db.Exec(
		`UPDATE company_certifications
		 SET document_path=$1, document_mime_type=$2, document_size_bytes=$3, document_sha256=$4,
		     document_uploaded_by=$5, document_uploaded_at=$6
		 WHERE id=$7`,
		relPath, "application/pdf", len(content), checksum, userID, time.Now(), id,
	)
	if err != nil {
		serverError(w, "uploadCertificationDocument update row", err)
		return
	}

	row := db.QueryRow(`SELECT id, company_id, certification_type_id, status, issued_at, expires_at,
	                            reference_number, evidence_source, recorded_by, recorded_at,
	                            document_path, document_mime_type, document_size_bytes, document_sha256,
	                            document_uploaded_by, document_uploaded_at
	                     FROM company_certifications WHERE id=$1`, id)
	cc, err := scanCompanyCertification(row)
	if err != nil {
		serverError(w, "uploadCertificationDocument reload", err)
		return
	}
	json.NewEncoder(w).Encode(cc)
}
