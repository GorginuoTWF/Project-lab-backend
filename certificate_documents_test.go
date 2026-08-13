package main

import "testing"

// resolveEvidencePath is the only thing standing between a corrupted or
// malicious document_path value and the filesystem outside the evidence
// root — see certificate_documents.go. There is no live HTTP attack
// surface for this today (document_path is never accepted from a client;
// it's only ever set by seed migrations), but that's exactly why this
// needs a direct test rather than relying on manual curl probing to catch
// a regression if an upload endpoint is added later.
func TestResolveEvidencePathRejectsTraversal(t *testing.T) {
	t.Setenv("EVIDENCE_ROOT", ".")

	cases := []struct {
		name    string
		relPath string
		wantErr bool
	}{
		{"plain demo file", "demo-evidence/gdp-alpha-valid.pdf", false},
		{"plain storage file", "evidence-storage/abc123.pdf", false},
		{"dotdot escape", "../../../../etc/passwd", true},
		{"embedded dotdot escape", "demo-evidence/../../etc/passwd", true},
		{"absolute-looking escape", "demo-evidence/../../../../../windows/system32/config/sam", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolveEvidencePath(tc.relPath)
			if tc.wantErr && err == nil {
				t.Errorf("resolveEvidencePath(%q): expected an error, got none", tc.relPath)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("resolveEvidencePath(%q): unexpected error: %v", tc.relPath, err)
			}
		})
	}
}
