package compliance

import (
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func dp(s string) *time.Time {
	t := d(s)
	return &t
}

func hp(hours float64) *float64 { return &hours }

const gdp = 1 // arbitrary certification_type_id used throughout

// daysBetween is a small readability helper for tests that need to express
// "this stop's ETA should land N days after assessmentDate" as an
// ExpectedDurationHours value.
func daysBetween(days int) *float64 { return hp(float64(days) * 24) }

func TestAssessLane_AllFiveStatuses(t *testing.T) {
	// A lone (origin) stop's own assessedAgainst is always assessmentDate
	// itself — no legs needed to reach it.
	assessmentDate := d("2026-06-15")
	window := 30 * 24 * time.Hour

	cases := []struct {
		name     string
		record   *CertRecord // nil = no record at all
		expected Status
	}{
		{
			name:     "valid: expires comfortably after arrival + window",
			record:   &CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-12-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")},
			expected: StatusValid,
		},
		{
			name:     "expiring_soon: valid on arrival, expires within window after",
			record:   &CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-20"), HasDocument: true, VerifiedAt: dp("2026-01-01")},
			expected: StatusExpiringSoon,
		},
		{
			name:     "expired: expires before arrival",
			record:   &CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")},
			expected: StatusExpired,
		},
		{
			name:     "not_held: explicit confirmation of absence",
			record:   &CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: false},
			expected: StatusNotHeld,
		},
		{
			name:     "unknown: no record on file",
			record:   nil,
			expected: StatusUnknown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var records []CertRecord
			if tc.record != nil {
				records = append(records, *tc.record)
			}
			stops := []Stop{{Sequence: 1, CompanyID: 1}}
			reqs := []Requirement{{CertificationTypeID: gdp}}

			result := AssessLane(stops, reqs, records, assessmentDate, window)

			if len(result.Cells) != 1 {
				t.Fatalf("expected 1 cell, got %d", len(result.Cells))
			}
			if got := result.Cells[0].Status; got != tc.expected {
				t.Errorf("status = %q, want %q", got, tc.expected)
			}
		})
	}
}

func TestAssessLane_ComputedETAOnADownstreamStop_NotJustTheAssessmentMoment(t *testing.T) {
	// A certificate that reads as fine at the moment the assessment runs
	// but has already lapsed by the time the shipment actually reaches a
	// DOWNSTREAM stop must not be reported as valid — this is the whole
	// point of assessing against the computed ETA instead of "now".
	assessmentDate := d("2026-06-01")
	records := []CertRecord{{CompanyID: 2, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-10"), HasDocument: true, VerifiedAt: dp("2026-01-01")}}
	stops := []Stop{
		{Sequence: 1, CompanyID: 1},
		{Sequence: 2, CompanyID: 2},
	}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: daysBetween(19)}} // ETA at stop 2 = 2026-06-20
	reqs := []Requirement{{CertificationTypeID: gdp}}

	result := AssessLaneWithLegs(stops, legs, reqs, records, assessmentDate, 30*24*time.Hour)

	stop2Cell := findStopCell(t, result.Cells, 2)
	if got := stop2Cell.Status; got == StatusValid {
		t.Errorf("status = %q, must not be valid (expires before this stop's computed ETA)", got)
	}
	if got := stop2Cell.Status; got != StatusExpired {
		t.Errorf("status = %q, want %q", got, StatusExpired)
	}
}

func findStopCell(t *testing.T, cells []CellAssessment, stopSequence int) CellAssessment {
	t.Helper()
	for _, c := range cells {
		if c.StopSequence == stopSequence {
			return c
		}
	}
	t.Fatalf("no cell found for stop %d", stopSequence)
	return CellAssessment{}
}

func TestAssessLane_NoRecordAtAll_IsUnknownNotNotHeld(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}

	result := AssessLane(stops, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if got := result.Cells[0].Status; got != StatusUnknown {
		t.Errorf("status = %q, want %q (absence of a row must not read as a confirmed non-hold)", got, StatusUnknown)
	}
}

func TestAssessLane_ExplicitNotHeldRecord_IsNotHeldNotUnknown(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}
	records := []CertRecord{{CompanyID: 1, CertificationTypeID: gdp, Held: false, EvidenceSource: "audit call 2026-05-01"}}

	result := AssessLane(stops, reqs, records, d("2026-06-15"), 30*24*time.Hour)

	if got := result.Cells[0].Status; got != StatusNotHeld {
		t.Errorf("status = %q, want %q (a confirmed absence must be reported, not hidden behind unknown)", got, StatusNotHeld)
	}
}

func TestAssessLane_HeldRecordWithoutExpiry_IsUnknownNotValid(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}
	// HasDocument/VerifiedAt are set here specifically so this test isolates
	// the "no expiry" cause — without them, the record would already read
	// as unknown for the unrelated reason covered by the tests below.
	records := []CertRecord{{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: nil, HasDocument: true, VerifiedAt: dp("2026-01-01")}}

	result := AssessLane(stops, reqs, records, d("2026-06-15"), 30*24*time.Hour)

	if got := result.Cells[0].Status; got != StatusUnknown {
		t.Errorf("status = %q, want %q (an unverifiable expiry is not enough to call it valid)", got, StatusUnknown)
	}
}

// TestAssessLane_HeldRecordRequiresDocumentAndVerification covers the
// hardening added for feature/ui-fixes-and-route-estimate, Task 4: a
// self-declared "held" record must never read as valid/expiring_soon/
// expired on its own — it needs BOTH an attached document AND an
// auditor's verified_at stamp before the date-based logic even runs.
// Missing either one collapses the cell to unknown, same as having no
// record at all — the whole point being that an unevidenced or
// unverified claim carries no more weight than silence.
func TestAssessLane_HeldRecordRequiresDocumentAndVerification(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}
	farFutureExpiry := dp("2026-12-01") // would read as StatusValid if the gate below were absent

	cases := []struct {
		name   string
		record CertRecord
	}{
		{
			name:   "no document attached at all",
			record: CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: farFutureExpiry, HasDocument: false, VerifiedAt: nil},
		},
		{
			name:   "document attached but never verified by an auditor",
			record: CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: farFutureExpiry, HasDocument: true, VerifiedAt: nil},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := AssessLane(stops, reqs, []CertRecord{tc.record}, d("2026-06-01"), 30*24*time.Hour)
			if got := result.Cells[0].Status; got != StatusUnknown {
				t.Errorf("status = %q, want %q", got, StatusUnknown)
			}
		})
	}

	t.Run("document attached and verified reads normally", func(t *testing.T) {
		record := CertRecord{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: farFutureExpiry, HasDocument: true, VerifiedAt: dp("2026-01-01")}
		result := AssessLane(stops, reqs, []CertRecord{record}, d("2026-06-01"), 30*24*time.Hour)
		if got := result.Cells[0].Status; got != StatusValid {
			t.Errorf("status = %q, want %q once both document and verification are present", got, StatusValid)
		}
	})
}

func TestAssessLane_ExpiresExactlyOnArrivalDay(t *testing.T) {
	// Documented boundary choice: expires_at is the last valid day, so
	// expiring exactly on the arrival date still covers that stop —
	// falls into expiring_soon, not expired.
	assessmentDate := d("2026-06-15")
	records := []CertRecord{{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-15"), HasDocument: true, VerifiedAt: dp("2026-01-01")}}
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}

	result := AssessLane(stops, reqs, records, assessmentDate, 30*24*time.Hour)

	if got := result.Cells[0].Status; got == StatusExpired {
		t.Errorf("status = %q, expiring exactly on the arrival day must not read as already expired", got)
	}
	if got := result.Cells[0].Status; got != StatusExpiringSoon {
		t.Errorf("status = %q, want %q", got, StatusExpiringSoon)
	}
}

func TestAssessLane_NoStopsAndNoRequirements_DoesNotPanic(t *testing.T) {
	result := AssessLane(nil, nil, nil, d("2026-06-01"), 30*24*time.Hour)

	if len(result.Cells) != 0 {
		t.Errorf("expected 0 cells, got %d", len(result.Cells))
	}
	if result.Summary.TotalCells != 0 {
		t.Errorf("expected TotalCells = 0, got %d", result.Summary.TotalCells)
	}
	if result.Summary.UnknownCount != 0 {
		t.Errorf("expected UnknownCount = 0, got %d", result.Summary.UnknownCount)
	}
	if result.Summary.WorstStopSequence != nil {
		t.Errorf("expected no worst stop, got %v", *result.Summary.WorstStopSequence)
	}
}

// TestAssessLaneWithLegs_MissingLegDuration_ForcesUnknownAndMarksApproximate
// replaces the old "missing expected_arrival falls back to departure"
// test — round 2 removed that fallback entirely. A stop whose ETA can't
// be computed (a leg before it has no duration set) must never silently
// compare against the assessment date as if that were a real estimate —
// it becomes unknown, with Approximate=true signaling exactly why.
func TestAssessLaneWithLegs_MissingLegDuration_ForcesUnknownAndMarksApproximate(t *testing.T) {
	assessmentDate := d("2026-06-01")
	stops := []Stop{
		{Sequence: 1, CompanyID: 1},
		{Sequence: 2, CompanyID: 2},
	}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: nil}}
	reqs := []Requirement{{CertificationTypeID: gdp}}
	records := []CertRecord{{CompanyID: 2, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-12-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}}

	result := AssessLaneWithLegs(stops, legs, reqs, records, assessmentDate, 30*24*time.Hour)

	stop2Cell := findStopCell(t, result.Cells, 2)
	if stop2Cell.Status != StatusUnknown {
		t.Errorf("status = %q, want %q when this stop's ETA cannot be computed", stop2Cell.Status, StatusUnknown)
	}
	if !stop2Cell.Approximate {
		t.Error("expected Approximate = true when the leg's duration is missing")
	}

	// The origin stop itself (no incoming leg) is unaffected.
	stop1Cell := findStopCell(t, result.Cells, 1)
	if stop1Cell.Approximate {
		t.Error("the origin stop's own ETA is always the assessment date itself — should not be marked approximate")
	}
}

func TestAssessLaneWithLegs_MissingDurationPropagatesToLaterStops(t *testing.T) {
	// A gap in leg 1's duration must also make stop 3's ETA unresolvable,
	// not just stop 2's — the task's own wording ("don't substitute an
	// average") implies the gap can't be silently patched over further
	// down the route either.
	assessmentDate := d("2026-06-01")
	stops := []Stop{
		{Sequence: 1, CompanyID: 1},
		{Sequence: 2, CompanyID: 2},
		{Sequence: 3, CompanyID: 3},
	}
	legs := []Leg{
		{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: nil},
		{Sequence: 2, FromStopSequence: 2, ToStopSequence: 3, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: daysBetween(5)},
	}
	reqs := []Requirement{{CertificationTypeID: gdp}}

	result := AssessLaneWithLegs(stops, legs, reqs, nil, assessmentDate, 30*24*time.Hour)

	for _, seq := range []int{2, 3} {
		cell := findStopCell(t, result.Cells, seq)
		if cell.Status != StatusUnknown || !cell.Approximate {
			t.Errorf("stop %d: status=%q approximate=%v, want unknown+approximate (upstream leg duration missing)", seq, cell.Status, cell.Approximate)
		}
	}
}

func TestAssessLane_UnknownNeverCountedAsWorstStatus(t *testing.T) {
	// A lane where every cell is unknown must not report a "worst status"
	// of valid by coincidence of the zero value, nor should the unknown
	// cells get folded into the worst-stop ranking at all.
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}, {CertificationTypeID: 2}}

	result := AssessLane(stops, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if result.Summary.UnknownCount != 2 {
		t.Errorf("UnknownCount = %d, want 2", result.Summary.UnknownCount)
	}
	if result.Summary.WorstStopSequence != nil {
		t.Errorf("expected no worst stop identified when everything is unknown, got %v", *result.Summary.WorstStopSequence)
	}
}

// ── Legs (feature/carrier-compliance) ───────────────────────────────────

func companyID(id int) *int { return &id }

func TestAssessLaneWithLegs_LegScopedRequirement_GivesSameFiveStatusesAsStop(t *testing.T) {
	// "плечо с перевозчиком без нужного сертификата должно давать тот же
	// набор статусов, что и остановка" — a leg-scoped requirement must
	// reach every one of the five statuses exactly like a stop-scoped one
	// does, driven by the same cert-record shape.
	assessmentDate := d("2026-06-15") // origin's ETA == assessmentDate; a 0-hour leg keeps the destination stop's ETA identical, matching the old single-date test setup
	window := 30 * 24 * time.Hour
	// Both stops must be present so computeStopETAs can resolve stop 2's
	// ETA via the leg connecting them — the leg cell being asserted below
	// is keyed off that computed ETA, even though stop 2 itself has no
	// stop-scoped requirement in this test.
	stops := []Stop{{Sequence: 1, CompanyID: 1}, {Sequence: 2, CompanyID: 1}}

	cases := []struct {
		name     string
		record   *CertRecord
		expected Status
	}{
		{"valid", &CertRecord{CompanyID: 9, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-12-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}, StatusValid},
		{"expiring_soon", &CertRecord{CompanyID: 9, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-20"), HasDocument: true, VerifiedAt: dp("2026-01-01")}, StatusExpiringSoon},
		{"expired", &CertRecord{CompanyID: 9, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}, StatusExpired},
		{"not_held", &CertRecord{CompanyID: 9, CertificationTypeID: gdp, Held: false}, StatusNotHeld},
		{"unknown: no record", nil, StatusUnknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var records []CertRecord
			if tc.record != nil {
				records = append(records, *tc.record)
			}
			legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: hp(0)}}
			reqs := []Requirement{{CertificationTypeID: gdp, AppliesTo: ScopeLeg}}

			result := AssessLaneWithLegs(stops, legs, reqs, records, assessmentDate, window)

			if len(result.Cells) != 0 {
				t.Errorf("expected 0 stop cells for a leg-only requirement, got %d", len(result.Cells))
			}
			if len(result.LegCells) != 1 {
				t.Fatalf("expected 1 leg cell, got %d", len(result.LegCells))
			}
			if got := result.LegCells[0].Status; got != tc.expected {
				t.Errorf("status = %q, want %q", got, tc.expected)
			}
		})
	}
}

func TestAssessLaneWithLegs_LegCellsCountTowardSummary(t *testing.T) {
	// "...и попадать в сводку" — a leg cell must be counted exactly like a
	// stop cell in CountByStatus/UnknownCount/TotalCells, and be eligible
	// to become the worst entry.
	stops := []Stop{{Sequence: 1, CompanyID: 1}, {Sequence: 2, CompanyID: 1}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: hp(0)}}
	reqs := []Requirement{{CertificationTypeID: gdp, AppliesTo: ScopeLeg}}
	records := []CertRecord{{CompanyID: 9, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}} // expired

	result := AssessLaneWithLegs(stops, legs, reqs, records, d("2026-06-15"), 30*24*time.Hour)

	if result.Summary.TotalCells != 1 {
		t.Errorf("TotalCells = %d, want 1", result.Summary.TotalCells)
	}
	if result.Summary.CountByStatus[StatusExpired] != 1 {
		t.Errorf("CountByStatus[expired] = %d, want 1", result.Summary.CountByStatus[StatusExpired])
	}
	if result.Summary.WorstEntityType != "leg" {
		t.Errorf("WorstEntityType = %q, want %q", result.Summary.WorstEntityType, "leg")
	}
	if result.Summary.WorstLegSequence == nil || *result.Summary.WorstLegSequence != 1 {
		t.Errorf("WorstLegSequence = %v, want 1", result.Summary.WorstLegSequence)
	}
	if result.Summary.WorstStatus != StatusExpired {
		t.Errorf("WorstStatus = %q, want %q", result.Summary.WorstStatus, StatusExpired)
	}
}

func TestAssessLaneWithLegs_NoCarrierAssigned_IsUnknown(t *testing.T) {
	// Both stops present so the leg's ETA resolves — otherwise this would
	// pass for the wrong reason (unresolved ETA, not "no carrier").
	stops := []Stop{{Sequence: 1, CompanyID: 1}, {Sequence: 2, CompanyID: 1}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: nil, TransportMode: "Air Hub", ExpectedDurationHours: hp(0)}}
	reqs := []Requirement{{CertificationTypeID: gdp, AppliesTo: ScopeLeg}}

	result := AssessLaneWithLegs(stops, legs, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if got := result.LegCells[0].Status; got != StatusUnknown {
		t.Errorf("status = %q, want %q (no carrier assigned)", got, StatusUnknown)
	}
}

func TestAssessLaneWithLegs_StopScopedRequirement_NeverProducesALegCell(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}, {Sequence: 2, CompanyID: 1}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: hp(0)}}
	reqs := []Requirement{{CertificationTypeID: gdp}} // AppliesTo zero value == stop-only

	result := AssessLaneWithLegs(stops, legs, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if len(result.Cells) != 2 {
		t.Errorf("expected 1 stop cell per stop (2 stops), got %d", len(result.Cells))
	}
	if len(result.LegCells) != 0 {
		t.Errorf("expected 0 leg cells for a stop-only requirement, got %d", len(result.LegCells))
	}
}

func TestAssessLaneWithLegs_BothScopedRequirement_ProducesOneCellEach(t *testing.T) {
	// Both stops present so the leg's ETA resolves (see NoCarrierAssigned's
	// comment above) — with 2 stops, a ScopeBoth requirement produces one
	// stop cell per stop plus one leg cell.
	stops := []Stop{{Sequence: 1, CompanyID: 1}, {Sequence: 2, CompanyID: 1}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: hp(0)}}
	reqs := []Requirement{{CertificationTypeID: gdp, AppliesTo: ScopeBoth}}

	result := AssessLaneWithLegs(stops, legs, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if len(result.Cells) != 2 {
		t.Errorf("expected 2 stop cells (one per stop), got %d", len(result.Cells))
	}
	if len(result.LegCells) != 1 {
		t.Errorf("expected 1 leg cell, got %d", len(result.LegCells))
	}
	if result.Summary.TotalCells != 3 {
		t.Errorf("TotalCells = %d, want 3", result.Summary.TotalCells)
	}
}

func TestAssessLaneWithLegs_TransportModeRestrictsRequirement(t *testing.T) {
	// A requirement scoped to legs AND restricted to "Air Hub" must not
	// apply to a ground leg at all — not even as an unknown cell, since
	// the requirement plain doesn't apply to this leg.
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Ground/Reefer", ExpectedDurationHours: hp(0)}}
	reqs := []Requirement{{CertificationTypeID: gdp, AppliesTo: ScopeLeg, TransportMode: "Air Hub"}}

	result := AssessLaneWithLegs(stops, legs, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if len(result.LegCells) != 0 {
		t.Errorf("expected 0 leg cells (transport mode mismatch), got %d", len(result.LegCells))
	}
}

// ── No requirements (feature/product-catalog) ───────────────────────────

func TestAssessLane_NoRequirements_IsAThirdOutcomeNotUnknownOrError(t *testing.T) {
	// A product that genuinely requires nothing (e.g. plain packaging
	// cartons) must report a clean, green summary — not zero cells that
	// happen to look the same as "nothing was assessed", and definitely
	// not any unknown cells (there's nothing to be unknown about).
	stops := []Stop{
		{Sequence: 1, CompanyID: 1},
		{Sequence: 2, CompanyID: 2},
	}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Ground/Reefer", ExpectedDurationHours: daysBetween(2)}}

	result := AssessLaneWithLegs(stops, legs, nil, nil, d("2026-06-01"), 30*24*time.Hour)

	if !result.Summary.NoRequirements {
		t.Error("expected NoRequirements = true when zero requirements are passed in")
	}
	if len(result.Cells) != 0 || len(result.LegCells) != 0 {
		t.Errorf("expected 0 cells of any kind, got %d stop cells and %d leg cells", len(result.Cells), len(result.LegCells))
	}
	if result.Summary.UnknownCount != 0 {
		t.Errorf("UnknownCount = %d, want 0 — nothing to check means nothing unknown either", result.Summary.UnknownCount)
	}
	if result.Summary.WorstStatus != StatusValid {
		t.Errorf("WorstStatus = %q, want %q (a clean summary, not an error state)", result.Summary.WorstStatus, StatusValid)
	}
	if result.Summary.WorstEntityType != "" {
		t.Errorf("expected no worst entity identified, got %q", result.Summary.WorstEntityType)
	}
}

func TestAssessLane_HasRequirements_NoRequirementsIsFalse(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	reqs := []Requirement{{CertificationTypeID: gdp}}

	result := AssessLaneWithLegs(stops, nil, reqs, nil, d("2026-06-15"), 30*24*time.Hour)

	if result.Summary.NoRequirements {
		t.Error("expected NoRequirements = false when requirements are present")
	}
}

func TestAssessLane_WorstStopIdentifiesTheMostSevereStop(t *testing.T) {
	stops := []Stop{
		{Sequence: 1, CompanyID: 1},
		{Sequence: 2, CompanyID: 2},
	}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, CarrierCompanyID: companyID(9), TransportMode: "Air Hub", ExpectedDurationHours: daysBetween(5)}}
	reqs := []Requirement{{CertificationTypeID: gdp}}
	records := []CertRecord{
		{CompanyID: 1, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-12-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}, // valid
		{CompanyID: 2, CertificationTypeID: gdp, Held: true, ExpiresAt: dp("2026-06-01"), HasDocument: true, VerifiedAt: dp("2026-01-01")}, // expired
	}

	result := AssessLaneWithLegs(stops, legs, reqs, records, d("2026-06-01"), 30*24*time.Hour)

	if result.Summary.WorstStopSequence == nil || *result.Summary.WorstStopSequence != 2 {
		t.Errorf("expected worst stop = 2, got %v", result.Summary.WorstStopSequence)
	}
	if result.Summary.WorstStatus != StatusExpired {
		t.Errorf("WorstStatus = %q, want %q", result.Summary.WorstStatus, StatusExpired)
	}
}

// ── computeStopETAs (Blok 1, round 2) ───────────────────────────────────

func TestComputeStopETAs_OriginStopIsAssessmentDateItself(t *testing.T) {
	stops := []Stop{{Sequence: 1, CompanyID: 1}}
	assessmentDate := d("2026-06-01")

	eta := computeStopETAs(stops, nil, assessmentDate)

	got, ok := eta[1]
	if !ok || !got.Equal(assessmentDate) {
		t.Errorf("origin ETA = %v (ok=%v), want %v", got, ok, assessmentDate)
	}
}

func TestComputeStopETAs_AccumulatesDurationAcrossMultipleLegs(t *testing.T) {
	assessmentDate := d("2026-06-01")
	stops := []Stop{{Sequence: 1}, {Sequence: 2}, {Sequence: 3}}
	legs := []Leg{
		{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, ExpectedDurationHours: hp(24)},
		{Sequence: 2, FromStopSequence: 2, ToStopSequence: 3, ExpectedDurationHours: hp(48)},
	}

	eta := computeStopETAs(stops, legs, assessmentDate)

	want3 := assessmentDate.Add(72 * time.Hour)
	got3, ok := eta[3]
	if !ok || !got3.Equal(want3) {
		t.Errorf("stop 3 ETA = %v (ok=%v), want %v", got3, ok, want3)
	}
}

func TestComputeStopETAs_MissingDurationOmitsStopFromMap(t *testing.T) {
	stops := []Stop{{Sequence: 1}, {Sequence: 2}}
	legs := []Leg{{Sequence: 1, FromStopSequence: 1, ToStopSequence: 2, ExpectedDurationHours: nil}}

	eta := computeStopETAs(stops, legs, d("2026-06-01"))

	if _, ok := eta[2]; ok {
		t.Error("expected stop 2 to be absent from the ETA map when its leg's duration is missing")
	}
}

// ── AssessRecordStatus (Этап 4, feature/ui-fixes-and-route-estimate
// follow-up) — the shared per-record decision assessCell/assessLegCell
// now both delegate to, and the function a portfolio-wide "what's
// expiring in the next N days" report calls directly against today's
// date instead of a stop's arrival date. Exercised on its own, not just
// indirectly through AssessLane, so a regression here can't hide behind
// the lane-level tests above happening to cover the same branch.
func TestAssessRecordStatus(t *testing.T) {
	assessAgainst := d("2026-06-15")
	window := 30 * 24 * time.Hour

	cases := []struct {
		name     string
		record   CertRecord
		expected Status
	}{
		{
			name:     "not held: explicit confirmation of absence",
			record:   CertRecord{Held: false},
			expected: StatusNotHeld,
		},
		{
			name:     "held, no document at all: unknown",
			record:   CertRecord{Held: true, HasDocument: false, ExpiresAt: dp("2026-12-01")},
			expected: StatusUnknown,
		},
		{
			name:     "held, document but never verified: unknown",
			record:   CertRecord{Held: true, HasDocument: true, VerifiedAt: nil, ExpiresAt: dp("2026-12-01")},
			expected: StatusUnknown,
		},
		{
			name:     "held, document and verified, but no expiry date on file: unknown",
			record:   CertRecord{Held: true, HasDocument: true, VerifiedAt: dp("2026-01-01"), ExpiresAt: nil},
			expected: StatusUnknown,
		},
		{
			name:     "held, verified, expires before the assessed date: expired",
			record:   CertRecord{Held: true, HasDocument: true, VerifiedAt: dp("2026-01-01"), ExpiresAt: dp("2026-06-01")},
			expected: StatusExpired,
		},
		{
			name:     "held, verified, valid on the assessed date but lapses within the window after: expiring_soon",
			record:   CertRecord{Held: true, HasDocument: true, VerifiedAt: dp("2026-01-01"), ExpiresAt: dp("2026-06-20")},
			expected: StatusExpiringSoon,
		},
		{
			name:     "held, verified, expires comfortably after the window: valid",
			record:   CertRecord{Held: true, HasDocument: true, VerifiedAt: dp("2026-01-01"), ExpiresAt: dp("2026-12-01")},
			expected: StatusValid,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, reason := AssessRecordStatus(tc.record, assessAgainst, window)
			if status != tc.expected {
				t.Errorf("status = %q, want %q (reason: %q)", status, tc.expected, reason)
			}
			if reason == "" {
				t.Error("reason must never be empty")
			}
		})
	}
}

// TestAssessRecordStatus_UsableAgainstTodayNotJustAnArrivalDate proves the
// actual point of exporting this function: it works correctly when
// assessAgainst is "today" (a portfolio-wide expiring-soon report) rather
// than a lane stop's expected_arrival — nothing about it is secretly
// tied to lane/stop concepts.
func TestAssessRecordStatus_UsableAgainstTodayNotJustAnArrivalDate(t *testing.T) {
	today := d("2026-08-17")
	window := 30 * 24 * time.Hour
	record := CertRecord{Held: true, HasDocument: true, VerifiedAt: dp("2025-01-01"), ExpiresAt: dp("2026-09-01")}

	status, _ := AssessRecordStatus(record, today, window)
	if status != StatusExpiringSoon {
		t.Errorf("status = %q, want %q (expires 2026-09-01, 15 days after 'today' 2026-08-17, within a 30-day window)", status, StatusExpiringSoon)
	}
}
