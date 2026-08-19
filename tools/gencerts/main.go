// Command gencerts renders the five SAMPLE certificate-evidence documents
// used by the compliance demo data (see migrations/0012_seed_certification_documents.sql).
// It writes raw PDF bytes by hand — no third-party PDF library — since the
// documents only need standard-14 fonts, simple text/line drawing, and a
// rotated watermark, all of which plain PDF operators cover.
//
// Run once from the backend repo root:
//
//	go run ./tools/gencerts
//
// It (re)writes the PDFs under demo-evidence/ and prints each file's size
// and SHA-256 so those exact values can be hardcoded into the seed
// migration — the checksum stored in the DB must match the committed
// file byte-for-byte, so it has to come from the actual generated output,
// not be guessed.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type certSpec struct {
	filename       string
	statement      bool // true = statement of non-compliance, false = certificate
	certNumber     string
	certNumberTag  string // label for the number field
	companyName    string
	siteAddress    string
	scope          string
	inspectionDate string
	issueDate      string
	issueDateTag   string
	expiryDate     string // empty when statement
	statusLabel    string
	statusColor    [3]float64
	narrative      []string
}

func main() {
	outDir := "demo-evidence"
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "mkdir:", err)
		os.Exit(1)
	}

	specs := []certSpec{
		{
			filename:       "gdp-alpha-valid.pdf",
			certNumber:     "GDP-ALPHA-001",
			certNumberTag:  "Certificate Number",
			companyName:    "Alpha Pharma Manufacturing",
			siteAddress:    "Industriestrasse 14, 51063 Cologne, Germany",
			scope:          "Manufacture, storage and wholesale distribution of human medicinal products",
			inspectionDate: "2024-12-15",
			issueDate:      "2025-01-01",
			issueDateTag:   "Issue Date",
			expiryDate:     "2027-06-01",
			statusLabel:    "VALID",
			statusColor:    [3]float64{0.10, 0.55, 0.25},
			narrative: []string{
				"This certifies that the site named below was found, upon inspection, to operate",
				"in accordance with the Guidelines of 5 November 2013 on Good Distribution Practice",
				"of medicinal products for human use (2013/C 343/01).",
			},
		},
		{
			filename:       "gdp-epsilon-expiring-soon.pdf",
			certNumber:     "GDP-EPSILON-001",
			certNumberTag:  "Certificate Number",
			companyName:    "Epsilon Cross-Dock Hub",
			siteAddress:    "Handelsstrasse 9, 4020 Linz, Austria",
			scope:          "Storage and distribution of human medicinal products, including cold-chain (2-8C) handling",
			inspectionDate: "2024-11-10",
			issueDate:      "2025-01-01",
			issueDateTag:   "Issue Date",
			expiryDate:     "2026-10-02",
			statusLabel:    "VALID (EXPIRES SOON)",
			statusColor:    [3]float64{0.85, 0.55, 0.05},
			narrative: []string{
				"This certifies that the site named below was found, upon inspection, to operate",
				"in accordance with the Guidelines of 5 November 2013 on Good Distribution Practice",
				"of medicinal products for human use (2013/C 343/01).",
			},
		},
		{
			filename:       "gdp-beta-expired.pdf",
			certNumber:     "GDP-BETA-001",
			certNumberTag:  "Certificate Number",
			companyName:    "Beta Cold Warehouse",
			siteAddress:    "Rotterdam Port Logistics Park, Building 4, 3199 Rotterdam, Netherlands",
			scope:          "Storage and distribution of human medicinal products, including cold-chain (2-8C) handling",
			inspectionDate: "2023-11-20",
			issueDate:      "2024-01-01",
			issueDateTag:   "Issue Date",
			expiryDate:     "2026-09-05",
			statusLabel:    "EXPIRED",
			statusColor:    [3]float64{0.75, 0.15, 0.15},
			narrative: []string{
				"This certifies that the site named below was found, upon inspection, to operate",
				"in accordance with the Guidelines of 5 November 2013 on Good Distribution Practice",
				"of medicinal products for human use (2013/C 343/01).",
			},
		},
		{
			filename:       "gdp-brussels-cold-chain-partners-valid.pdf",
			certNumber:     "GDP-BRU-COLD-001",
			certNumberTag:  "Certificate Number",
			companyName:    "Brussels Cold Chain Partners",
			siteAddress:    "Havenlaan 86, 1000 Brussels, Belgium",
			scope:          "Storage and distribution of human medicinal products, including cold-chain (2-8C) handling",
			inspectionDate: "2025-05-12",
			issueDate:      "2025-06-01",
			issueDateTag:   "Issue Date",
			expiryDate:     "2028-06-01",
			statusLabel:    "VALID",
			statusColor:    [3]float64{0.10, 0.55, 0.25},
			narrative: []string{
				"This certifies that the site named below was found, upon inspection, to operate",
				"in accordance with the Guidelines of 5 November 2013 on Good Distribution Practice",
				"of medicinal products for human use (2013/C 343/01).",
			},
		},
		{
			filename:       "gdp-delta-statement-of-non-compliance.pdf",
			statement:      true,
			certNumber:     "FAGG-NC-2026-0417",
			certNumberTag:  "Reference Number",
			companyName:    "Delta Regional Distributor",
			siteAddress:    "Prumyslova 88, 14300 Prague, Czech Republic",
			scope:          "Wholesale distribution of human medicinal products (scope as applied for)",
			inspectionDate: "2026-06-18",
			issueDate:      "2026-07-01",
			issueDateTag:   "Date of Statement",
			statusLabel:    "NON-COMPLIANT",
			statusColor:    [3]float64{0.55, 0.10, 0.10},
			narrative: []string{
				"Following an on-site inspection conducted under Directive 2001/83/EC and the",
				"Guideline of 5 November 2013 on Good Distribution Practice (2013/C 343/01), the",
				"competent authority did not find sufficient evidence that the site holds a valid",
				"Good Distribution Practice certification for the scope described below.",
			},
		},
	}

	for _, spec := range specs {
		data := buildCertPDF(spec)
		path := filepath.Join(outDir, spec.filename)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write", path, ":", err)
			os.Exit(1)
		}
		sum := sha256.Sum256(data)
		fmt.Printf("%-42s size=%-6d sha256=%s\n", spec.filename, len(data), hex.EncodeToString(sum[:]))
	}
}

// ── PDF construction ─────────────────────────────────────────────────────

const (
	pageW = 595.0
	pageH = 842.0
)

func buildCertPDF(spec certSpec) []byte {
	content := buildContentStream(spec)

	var objs []string
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>")
	objs = append(objs, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	objs = append(objs, fmt.Sprintf(
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] "+
			"/Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> /Contents 4 0 R >>",
		pageW, pageH,
	))
	objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>")

	var buf strings.Builder
	buf.WriteString("%PDF-1.4\n")

	offsets := make([]int, len(objs)+1) // 1-indexed; offsets[0] unused
	for i, body := range objs {
		n := i + 1
		offsets[n] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", n, body)
	}

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for n := 1; n <= len(objs); n++ {
		fmt.Fprintf(&buf, "%010d %05d n \n", offsets[n], 0)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF", len(objs)+1, xrefOffset)

	return []byte(buf.String())
}

func buildContentStream(spec certSpec) string {
	var sb strings.Builder

	// Outer + inner frame, dark navy, evoking an official document border.
	strokeRect(&sb, 36, 36, pageW-72, pageH-72, 0.05, 0.15, 0.35, 2.0)
	strokeRect(&sb, 44, 44, pageW-88, pageH-88, 0.35, 0.40, 0.55, 0.75)

	title := "CERTIFICATE OF GOOD DISTRIBUTION PRACTICE (GDP)"
	if spec.statement {
		title = "STATEMENT OF NON-COMPLIANCE - GOOD DISTRIBUTION PRACTICE (GDP)"
	}
	centeredText(&sb, pageH-82, 16, true, 0.05, 0.10, 0.25, title)
	centeredText(&sb, pageH-104, 10.5, false, 0.30, 0.30, 0.30,
		"Federal Agency for Medicines and Health Products (FAGG / AFMPS) - Kingdom of Belgium")

	rule(&sb, 64, pageH-116, pageW-64, pageH-116, 0.55, 0.75)

	y := pageH - 150
	field := func(label, value string) {
		text(&sb, 64, y, 8.5, true, 0.35, 0.35, 0.35, strings.ToUpper(label))
		y -= 15
		text(&sb, 64, y, 11.5, false, 0.05, 0.05, 0.05, value)
		y -= 24
	}
	field(spec.certNumberTag, spec.certNumber)
	field("Certification Type", "Good Distribution Practice (GDP) - Directive 2001/83/EC")
	field("Site / Holder", spec.companyName)
	field("Site Address", spec.siteAddress)
	field("Scope of Activity", spec.scope)
	field("Inspection Date", spec.inspectionDate)
	field(spec.issueDateTag, spec.issueDate)
	if spec.expiryDate != "" {
		field("Expiry Date", spec.expiryDate)
	} else {
		field("Expiry Date", "N/A - statement of non-compliance carries no expiry")
	}

	// Status badge, upper right.
	fillRect(&sb, pageW-190, pageH-138, 130, 24, spec.statusColor[0], spec.statusColor[1], spec.statusColor[2])
	centeredTextInBox(&sb, pageW-190, pageH-131, 130, 9.5, true, 1, 1, 1, spec.statusLabel)

	y -= 6
	for _, line := range spec.narrative {
		text(&sb, 64, y, 10, false, 0.15, 0.15, 0.15, line)
		y -= 15
	}

	y -= 20
	rule(&sb, 64, y, pageW-64, y, 0.55, 0.75)
	y -= 22
	text(&sb, 64, y, 8.5, false, 0.30, 0.30, 0.30,
		"Issued pursuant to Directive 2001/83/EC on the Community code relating to medicinal")
	y -= 13
	text(&sb, 64, y, 8.5, false, 0.30, 0.30, 0.30,
		"products for human use, and the Guideline of 5 November 2013 on Good Distribution")
	y -= 13
	text(&sb, 64, y, 8.5, false, 0.30, 0.30, 0.30,
		"Practice of medicinal products for human use (2013/C 343/01).")

	text(&sb, 64, 70, 8, true, 0.55, 0.15, 0.15,
		"THIS IS A COMPUTER-GENERATED SAMPLE DOCUMENT CREATED FOR DEMONSTRATION PURPOSES ONLY.")
	text(&sb, 64, 58, 8, false, 0.40, 0.40, 0.40,
		"It does not certify any real company, site, or product, and has no legal validity.")

	// Diagonal SAMPLE watermark, drawn last, twice for coverage.
	watermark(&sb, pageW*0.5, pageH*0.62, 34, "SAMPLE - NOT A REAL CERTIFICATE")
	watermark(&sb, pageW*0.5, pageH*0.30, 34, "SAMPLE - NOT A REAL CERTIFICATE")

	return sb.String()
}

func escape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return r.Replace(s)
}

func text(sb *strings.Builder, x, y, size float64, bold bool, r, g, b float64, s string) {
	font := "F1"
	if bold {
		font = "F2"
	}
	fmt.Fprintf(sb, "BT %.3f %.3f %.3f rg /%s %.1f Tf 1 0 0 1 %.2f %.2f Tm (%s) Tj ET\n",
		r, g, b, font, size, x, y, escape(s))
}

// avgCharWidth approximates a Helvetica(-Bold) glyph's width as a fraction
// of its point size — accurate enough to center short headings and
// watermark text without embedding real font metrics.
func avgCharWidth(bold bool) float64 {
	if bold {
		return 0.56
	}
	return 0.50
}

func centeredText(sb *strings.Builder, y, size float64, bold bool, r, g, b float64, s string) {
	width := float64(len(s)) * size * avgCharWidth(bold)
	x := (pageW - width) / 2
	text(sb, x, y, size, bold, r, g, b, s)
}

func centeredTextInBox(sb *strings.Builder, boxX, y, boxW, size float64, bold bool, r, g, b float64, s string) {
	width := float64(len(s)) * size * avgCharWidth(bold)
	x := boxX + (boxW-width)/2
	text(sb, x, y, size, bold, r, g, b, s)
}

func strokeRect(sb *strings.Builder, x, y, w, h, r, g, b, lineWidth float64) {
	fmt.Fprintf(sb, "%.3f %.3f %.3f RG %.2f w %.2f %.2f %.2f %.2f re S\n", r, g, b, lineWidth, x, y, w, h)
}

func fillRect(sb *strings.Builder, x, y, w, h, r, g, b float64) {
	fmt.Fprintf(sb, "%.3f %.3f %.3f rg %.2f %.2f %.2f %.2f re f\n", r, g, b, x, y, w, h)
}

func rule(sb *strings.Builder, x1, y1, x2, y2, gray, _ float64) {
	fmt.Fprintf(sb, "%.3f %.3f %.3f RG 0.75 w %.2f %.2f m %.2f %.2f l S\n", gray, gray, gray, x1, y1, x2, y2)
}

// watermark draws diagonal, light-gray text centered on (cx, cy), rotated
// 45 degrees, standing in for real transparency (this generator sticks to
// plain fill color rather than pulling in an ExtGState/alpha graphics
// state, since a pale gray reads the same as a watermark at normal
// document viewing sizes).
func watermark(sb *strings.Builder, cx, cy, size float64, s string) {
	const angleDeg = 45.0
	theta := angleDeg * math.Pi / 180
	cosT, sinT := math.Cos(theta), math.Sin(theta)
	width := float64(len(s)) * size * avgCharWidth(true)
	height := size
	startX := cx - (width/2)*cosT + (height/2)*sinT
	startY := cy - (width/2)*sinT - (height/2)*cosT
	fmt.Fprintf(sb, "q 0.82 0.82 0.82 rg BT /F2 %s Tf %.6f %.6f %.6f %.6f %.2f %.2f Tm (%s) Tj ET Q\n",
		strconv.FormatFloat(size, 'f', 1, 64), cosT, sinT, -sinT, cosT, startX, startY, escape(s))
}
