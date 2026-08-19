package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestCheckCertificationDocumentIntegrity covers all three outcomes.
// Deliberately writes its fixture file under t.TempDir() (via
// EVIDENCE_ROOT) rather than anywhere under demo-evidence/ — this test
// corrupts a file on purpose, and demo-evidence/ is committed, shared
// fixture data that other tests/manual verification rely on staying
// intact.
func TestCheckCertificationDocumentIntegrity(t *testing.T) {
	conn := testDB(t)
	t.Cleanup(func() { conn.Close() })
	db = conn

	evidenceRootDir := t.TempDir()
	t.Setenv("EVIDENCE_ROOT", evidenceRootDir)

	const relPath = "integrity-test/sample.pdf"
	fullPath := filepath.Join(evidenceRootDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("could not create fixture dir: %v", err)
	}
	original := []byte("%PDF-1.4\nnot a real PDF, just needs stable bytes to hash\n")
	if err := os.WriteFile(fullPath, original, 0o644); err != nil {
		t.Fatalf("could not write fixture file: %v", err)
	}
	sum := sha256.Sum256(original)
	originalHash := hex.EncodeToString(sum[:])

	var userID, companyID, certTypeID int
	if err := conn.QueryRow(
		"INSERT INTO users (name, email, password) VALUES ('Integrity Test User', 'integrity-test-" + time.Now().Format("20060102150405.000000000") + "@example.com', 'x') RETURNING id",
	).Scan(&userID); err != nil {
		t.Fatalf("fixture: insert user: %v", err)
	}
	if err := conn.QueryRow(
		"INSERT INTO companies (name, country, role) VALUES ('Integrity Test Co', 'XX', 'manufacturer') RETURNING id",
	).Scan(&companyID); err != nil {
		t.Fatalf("fixture: insert company: %v", err)
	}
	if err := conn.QueryRow(
		"INSERT INTO certification_types (code, name, issuing_body) VALUES ('INTEGTEST', 'Integrity Test Cert', 'Test Body') RETURNING id",
	).Scan(&certTypeID); err != nil {
		t.Fatalf("fixture: insert certification_type: %v", err)
	}
	t.Cleanup(func() {
		conn.Exec("DELETE FROM company_certifications WHERE company_id=$1", companyID)
		conn.Exec("DELETE FROM companies WHERE id=$1", companyID)
		conn.Exec("DELETE FROM certification_types WHERE id=$1", certTypeID)
		conn.Exec("DELETE FROM users WHERE id=$1", userID)
	})

	// document_uploaded_by/document_uploaded_at are part of migration
	// 0011's all-or-nothing document-field constraint too — a NULL
	// document_path means every one of the six document_* columns must be
	// NULL, and a non-NULL one means all six must be set.
	insertRecord := func(t *testing.T, documentPath *string, docSHA *string, docSize *int64) int {
		t.Helper()
		var uploadedBy *int
		var uploadedAtExpr string
		if documentPath != nil {
			uploadedBy = &userID
			uploadedAtExpr = "now()"
		} else {
			uploadedAtExpr = "NULL"
		}
		var id int
		err := conn.QueryRow(
			`INSERT INTO company_certifications
				(company_id, certification_type_id, status, document_path, document_mime_type, document_size_bytes, document_sha256, document_uploaded_by, document_uploaded_at)
			 VALUES ($1, $2, 'held', $3, $4, $5, $6, $7, `+uploadedAtExpr+`)
			 RETURNING id`,
			companyID, certTypeID, documentPath, sqlNullableMime(documentPath), docSize, docSHA, uploadedBy,
		).Scan(&id)
		if err != nil {
			t.Fatalf("fixture: insert company_certifications: %v", err)
		}
		return id
	}

	checkIntegrity := func(t *testing.T, id int) documentIntegrityResult {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/company-certifications/"+strconv.Itoa(id)+"/document/integrity", nil)
		rec := httptest.NewRecorder()
		checkCertificationDocumentIntegrity(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var result documentIntegrityResult
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatalf("could not decode response: %v", err)
		}
		return result
	}

	t.Run("verified: file on disk hashes to the recorded checksum", func(t *testing.T) {
		size := int64(len(original))
		id := insertRecord(t, ptr(relPath), ptr(originalHash), &size)
		t.Cleanup(func() { conn.Exec("DELETE FROM company_certifications WHERE id=$1", id) })

		result := checkIntegrity(t, id)
		if result.Status != "verified" {
			t.Errorf("status = %q, want %q", result.Status, "verified")
		}
		if result.ExpectedSHA256 == nil || result.ActualSHA256 == nil || *result.ExpectedSHA256 != *result.ActualSHA256 {
			t.Errorf("expected/actual hashes should match: %+v", result)
		}
	})

	t.Run("mismatch: file corrupted after upload, one byte flipped", func(t *testing.T) {
		size := int64(len(original))
		id := insertRecord(t, ptr(relPath), ptr(originalHash), &size)
		t.Cleanup(func() { conn.Exec("DELETE FROM company_certifications WHERE id=$1", id) })

		corrupted := append([]byte(nil), original...)
		corrupted[0] ^= 0xFF // flip one byte
		if err := os.WriteFile(fullPath, corrupted, 0o644); err != nil {
			t.Fatalf("could not corrupt fixture file: %v", err)
		}
		t.Cleanup(func() { os.WriteFile(fullPath, original, 0o644) }) // restore for the next subtest

		result := checkIntegrity(t, id)
		if result.Status != "mismatch" {
			t.Errorf("status = %q, want %q", result.Status, "mismatch")
		}
		if result.ExpectedSHA256 == nil || *result.ExpectedSHA256 != originalHash {
			t.Errorf("expected_sha256 = %v, want the original recorded hash %q", result.ExpectedSHA256, originalHash)
		}
		if result.ActualSHA256 == nil || *result.ActualSHA256 == originalHash {
			t.Errorf("actual_sha256 = %v, want a DIFFERENT hash from the corrupted bytes", result.ActualSHA256)
		}
	})

	t.Run("missing: no document_path recorded at all", func(t *testing.T) {
		id := insertRecord(t, nil, nil, nil)
		t.Cleanup(func() { conn.Exec("DELETE FROM company_certifications WHERE id=$1", id) })

		result := checkIntegrity(t, id)
		if result.Status != "missing" {
			t.Errorf("status = %q, want %q", result.Status, "missing")
		}
	})

	t.Run("missing: document_path recorded but file no longer exists on disk", func(t *testing.T) {
		size := int64(len(original))
		id := insertRecord(t, ptr("integrity-test/gone.pdf"), ptr(originalHash), &size)
		t.Cleanup(func() { conn.Exec("DELETE FROM company_certifications WHERE id=$1", id) })

		result := checkIntegrity(t, id)
		if result.Status != "missing" {
			t.Errorf("status = %q, want %q", result.Status, "missing")
		}
		if result.ExpectedSHA256 == nil || *result.ExpectedSHA256 != originalHash {
			t.Errorf("expected_sha256 should still be reported even when the file itself is gone: %+v", result)
		}
	})
}

func ptr[T any](v T) *T { return &v }

// sqlNullableMime keeps the INSERT above honest with migration 0011's
// all-or-nothing document-field constraint intent: a nil documentPath
// means no document at all, so mime type is nil too.
func sqlNullableMime(documentPath *string) *string {
	if documentPath == nil {
		return nil
	}
	return ptr("application/pdf")
}
