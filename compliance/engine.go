// Package compliance computes certificate compliance status for a lane's
// stops, independent of HTTP or the database. It only ever reasons about
// values passed in — no queries happen in here.
package compliance

import (
	"sort"
	"time"
)

// Status is one cell's outcome for a (stop, required certification) pair.
type Status string

const (
	StatusValid        Status = "valid"
	StatusExpiringSoon Status = "expiring_soon"
	StatusExpired      Status = "expired"
	StatusNotHeld      Status = "not_held"
	StatusUnknown      Status = "unknown"
)

// CertRecord mirrors one row of company_certifications. Held distinguishes
// a genuine certificate (status='held' in the DB) from an explicit
// "confirmed absent" attestation (status='not_held').
type CertRecord struct {
	CompanyID           int
	CertificationTypeID int
	Held                bool
	IssuedAt            *time.Time
	ExpiresAt           *time.Time
	EvidenceSource      string
	RecordedAt          time.Time

	// HasDocument and VerifiedAt gate whether a held record can ever reach
	// valid/expiring_soon/expired — see assessCell/assessLegCell. Both are
	// required, not just one: a document with no auditor sign-off is still
	// just an unverified claim, and the reverse (verified, no document)
	// shouldn't exist — the API layer already refuses to produce it
	// (verifyCompanyCertification requires a document first) — but the
	// engine checks both explicitly rather than trusting that invariant
	// blindly from outside the package.
	HasDocument bool
	VerifiedAt  *time.Time
}

// Stop is one lane_stops row.
type Stop struct {
	Sequence  int
	CompanyID int
}

// Leg is one lane_legs row — the transport connecting FromStopSequence and
// ToStopSequence. CarrierCompanyID is nil when no carrier has been
// assigned to this leg (the carrier is itself a companies row, same
// catalog stops use). ExpectedDurationHours is nil when lead time hasn't
// been entered for this leg — see computeStopETAs: a lane with a gap
// anywhere in its leg durations cannot compute an ETA for that stop or any
// stop after it, and must not silently treat the gap as zero hours.
type Leg struct {
	Sequence              int
	FromStopSequence      int
	ToStopSequence        int
	CarrierCompanyID      *int
	TransportMode         string
	ExpectedDurationHours *float64
}

// RequirementScope controls whether a product_requirements row applies to
// stops, legs, or both — see Requirement.AppliesTo.
type RequirementScope string

const (
	ScopeStop RequirementScope = "stop"
	ScopeLeg  RequirementScope = "leg"
	ScopeBoth RequirementScope = "both"
)

// Requirement is one product_requirements row. AppliesTo's zero value ("")
// behaves identically to ScopeStop, so every pre-existing call site (and
// every test in engine_test.go, none of which set AppliesTo) keeps
// working unchanged — this field is additive, not a breaking change to
// the type. TransportMode, when non-empty, additionally restricts a
// leg-scoped requirement to legs using that exact transport mode (e.g. a
// requirement that only applies to "Air Hub" legs); stop-scoped
// requirements ignore it entirely.
type Requirement struct {
	CertificationTypeID int
	AppliesTo           RequirementScope
	TransportMode       string
}

func (r Requirement) appliesToStops() bool {
	return r.AppliesTo == "" || r.AppliesTo == ScopeStop || r.AppliesTo == ScopeBoth
}

func (r Requirement) appliesToLeg(leg Leg) bool {
	if r.AppliesTo != ScopeLeg && r.AppliesTo != ScopeBoth {
		return false
	}
	return r.TransportMode == "" || r.TransportMode == leg.TransportMode
}

// CellAssessment is the result for a single (stop, required certification) pair.
type CellAssessment struct {
	StopSequence        int
	CompanyID           int
	CertificationTypeID int
	Status              Status
	Reason              string
	ExpiresAt           *time.Time // nil unless a held record with an expiry was found
	EvidenceSource      string
	AssessedAgainst     time.Time // the date the expiry was compared to
	// Approximate is true exactly when this stop's ETA could not be
	// computed (a lead time is missing on an earlier leg of the route) —
	// AssessedAgainst is then just the assessment date itself, not a real
	// comparison basis, and Status is forced to StatusUnknown regardless
	// of what certificate records exist. False means the ETA was
	// successfully computed from assessmentDate + cumulative leg
	// durations (round 2 of the risk-explainability branch — there is no
	// more "a real stored arrival date was used" case, every date is now
	// computed).
	Approximate bool
}

// LegCellAssessment mirrors CellAssessment for a (leg, required
// certification) pair. CarrierCompanyID is nil exactly when the leg has
// no carrier assigned — the same "the record itself doesn't exist"
// pattern the compliance model has used since feature/compliance-risk, so
// this reads as unknown rather than any kind of confirmed absence.
type LegCellAssessment struct {
	LegSequence         int
	CarrierCompanyID    *int
	CertificationTypeID int
	Status              Status
	Reason              string
	ExpiresAt           *time.Time
	EvidenceSource      string
	AssessedAgainst     time.Time
	Approximate         bool // see CellAssessment.Approximate's doc comment — same meaning, this leg's destination-stop ETA
}

// Summary aggregates a lane's stop AND leg cells together — a leg cell
// counts toward CountByStatus/UnknownCount/TotalCells exactly like a stop
// cell does, and can become the worst entry, same as the task requires
// ("плечо... должно... попадать в сводку"). UnknownCount is tracked
// separately from CountByStatus's other entries on purpose — callers must
// not fold it into either a "good" or "bad" reading (see the package doc
// above).
type Summary struct {
	CountByStatus     map[Status]int
	WorstStopSequence *int   // set only when WorstEntityType == "stop"
	WorstLegSequence  *int   // set only when WorstEntityType == "leg"
	WorstEntityType   string // "stop" | "leg" | "" if nothing exceeded valid
	WorstStatus       Status
	UnknownCount      int
	TotalCells        int
	// NoRequirements is true when the caller passed zero requirements —
	// e.g. a product whose catalog entry genuinely has nothing to check
	// (feature/product-catalog, Stage 3). This is its own third outcome,
	// deliberately distinct from both "valid" (checked, found fine) and
	// "unknown" (should have been checked, wasn't) — TotalCells == 0 alone
	// is ambiguous between "nothing to check" and "nothing was assessed
	// for some other reason", so callers must read this flag rather than
	// infer it from a zero count.
	NoRequirements bool
}

// Assessment is the full result of AssessLane / AssessLaneWithLegs.
type Assessment struct {
	Cells    []CellAssessment
	LegCells []LegCellAssessment
	Summary  Summary
}

// severity ranks statuses for "which stop is worst" purposes. StatusUnknown
// is deliberately absent from this map — it never competes for "worst",
// it is its own category (a gap in evidence, not a finding of any kind).
var severity = map[Status]int{
	StatusValid:        0,
	StatusExpiringSoon: 1,
	StatusExpired:      2,
	StatusNotHeld:      2, // as serious as expired: the product cannot legally be at this stop either way
}

// AssessLane evaluates every (stop x required certification) pair for a lane.
//
// Ambiguity resolved here, worth flagging explicitly: a certificate that
// expires strictly before a stop's arrival date is classified as `expired`
// (the shipment arrives to find it already lapsed) — this is the most
// severe, unambiguous case. `expiring_soon` instead covers a certificate
// that is still valid *on* the arrival date but lapses within
// expiringSoonWindow afterward (still covers this stop, but the margin is
// thin — worth a heads-up, not yet a violation). A certificate expiring
// exactly on the arrival date counts as still covering it (inclusive
// boundary: expires_at is the last valid day), so it falls into
// expiring_soon rather than expired.
//
// assessmentDate is the moment the assessment itself is being run (server
// time, never a user-typed date — round 2 of the risk-explainability
// branch removed date-entry from the UI entirely). Each stop's own
// assessedAgainst is assessmentDate plus the cumulative
// Leg.ExpectedDurationHours of every leg between the lane's origin and
// that stop — see computeStopETAs. A stop that can't get a computed ETA
// (a leg somewhere before it has no duration set) has every cell forced to
// StatusUnknown with Approximate=true, rather than silently comparing
// against assessmentDate itself as if that were a real estimate.
//
// AssessLane itself only ever assesses stops — it is kept as a thin
// legs=nil wrapper around AssessLaneWithLegs so every pre-existing
// caller/test (none of which know about legs) keeps working unchanged.
func AssessLane(stops []Stop, requirements []Requirement, records []CertRecord, assessmentDate time.Time, expiringSoonWindow time.Duration) Assessment {
	return AssessLaneWithLegs(stops, nil, requirements, records, assessmentDate, expiringSoonWindow)
}

// AssessLaneWithLegs is AssessLane extended to also assess the legs
// connecting consecutive stops. A carrier company is checked against
// leg-scoped requirements exactly the way a stop's company is checked
// against stop-scoped ones — same five statuses, same "absence of a row
// is unknown, not not_held" rule, same latestRecordByCompanyAndType
// lookup (a carrier is a company like any other, so no separate index is
// needed).
func AssessLaneWithLegs(stops []Stop, legs []Leg, requirements []Requirement, records []CertRecord, assessmentDate time.Time, expiringSoonWindow time.Duration) Assessment {
	latest := latestRecordByCompanyAndType(records)
	stopETA := computeStopETAs(stops, legs, assessmentDate)

	cells := make([]CellAssessment, 0, len(stops)*len(requirements))
	legCells := make([]LegCellAssessment, 0, len(legs)*len(requirements))
	counts := make(map[Status]int)
	var worstStopSeq, worstLegSeq *int
	var worstEntityType string
	worstStatus := StatusValid

	considerWorst := func(status Status, entityType string, stopSeq, legSeq *int) {
		if status == StatusUnknown {
			return
		}
		if severity[status] > severity[worstStatus] {
			worstStatus = status
			worstEntityType = entityType
			worstStopSeq = stopSeq
			worstLegSeq = legSeq
		}
	}

	for _, stop := range stops {
		eta, ok := stopETA[stop.Sequence]

		for _, req := range requirements {
			if !req.appliesToStops() {
				continue
			}
			var cell CellAssessment
			if ok {
				cell = assessCell(stop, req, latest, eta, false, expiringSoonWindow)
			} else {
				cell = unresolvedETACell(stop, req, assessmentDate)
			}
			cells = append(cells, cell)
			counts[cell.Status]++
			seq := stop.Sequence
			considerWorst(cell.Status, "stop", &seq, nil)
		}
	}

	for _, leg := range legs {
		eta, ok := stopETA[leg.ToStopSequence]

		for _, req := range requirements {
			if !req.appliesToLeg(leg) {
				continue
			}
			var cell LegCellAssessment
			if ok {
				cell = assessLegCell(leg, req, latest, eta, false, expiringSoonWindow)
			} else {
				cell = unresolvedETALegCell(leg, req, assessmentDate)
			}
			legCells = append(legCells, cell)
			counts[cell.Status]++
			seq := leg.Sequence
			considerWorst(cell.Status, "leg", nil, &seq)
		}
	}

	return Assessment{
		Cells:    cells,
		LegCells: legCells,
		Summary: Summary{
			CountByStatus:     counts,
			WorstStopSequence: worstStopSeq,
			WorstLegSequence:  worstLegSeq,
			WorstEntityType:   worstEntityType,
			WorstStatus:       worstStatus,
			UnknownCount:      counts[StatusUnknown],
			TotalCells:        len(cells) + len(legCells),
			NoRequirements:    len(requirements) == 0,
		},
	}
}

// AssessRecordStatus is the decision assessCell/assessLegCell each make
// once a record has actually been found: held vs not_held, the document+
// verification gate, then the expiry-vs-assessAgainst comparison. Both
// call this rather than duplicating the switch themselves (they only
// differ in the "no record found at all" / "no carrier assigned" cases,
// which are specific to their own entity type). Exported so callers
// outside this package needing the same rules against an arbitrary date
// — not tied to any specific lane/stop's arrival — never have to
// re-implement them; see main.go's getExpiringCertifications (Этап 4:
// "what's expiring across my whole portfolio in the next N days from
// today"), which calls this directly with assessAgainst = today.
//
// Reason strings here are deliberately date-neutral ("the assessed
// date") rather than repeating assessCell's former "this stop's arrival
// date" / assessLegCell's "this leg's arrival date" — a caller assessing
// against today, not an arrival, would find that wording misleading, and
// no test or UI text depends on the exact stop/leg phrasing.
func AssessRecordStatus(record CertRecord, assessAgainst time.Time, expiringSoonWindow time.Duration) (status Status, reason string) {
	switch {
	case !record.Held:
		return StatusNotHeld, "confirmed: does not hold this certification"
	case !record.HasDocument || record.VerifiedAt == nil:
		return StatusUnknown, "certification is claimed but has not been verified with evidence on file"
	case record.ExpiresAt == nil:
		return StatusUnknown, "certification is on file but has no recorded expiry date"
	case record.ExpiresAt.Before(assessAgainst):
		return StatusExpired, "expires before the assessed date"
	case !record.ExpiresAt.After(assessAgainst.Add(expiringSoonWindow)):
		return StatusExpiringSoon, "still valid on the assessed date but expires within the warning window afterward"
	default:
		return StatusValid, "covers the assessed date with a comfortable margin"
	}
}

// unresolvedETACell builds the forced-unknown cell for a stop whose ETA
// couldn't be computed — see computeStopETAs. Deliberately bypasses the
// normal record lookup entirely: even if a certificate record exists,
// there is no knowable arrival date to compare its expiry against, so
// claiming any status other than unknown would be a guess.
func unresolvedETACell(stop Stop, req Requirement, assessmentDate time.Time) CellAssessment {
	return CellAssessment{
		StopSequence:        stop.Sequence,
		CompanyID:           stop.CompanyID,
		CertificationTypeID: req.CertificationTypeID,
		Status:              StatusUnknown,
		Reason:              "cannot compute this stop's expected arrival — a lead time is missing on an earlier leg of the route",
		AssessedAgainst:     assessmentDate,
		Approximate:         true,
	}
}

func unresolvedETALegCell(leg Leg, req Requirement, assessmentDate time.Time) LegCellAssessment {
	return LegCellAssessment{
		LegSequence:         leg.Sequence,
		CarrierCompanyID:    leg.CarrierCompanyID,
		CertificationTypeID: req.CertificationTypeID,
		Status:              StatusUnknown,
		Reason:              "cannot compute this leg's expected arrival — a lead time is missing on an earlier leg of the route",
		AssessedAgainst:     assessmentDate,
		Approximate:         true,
	}
}

func assessCell(stop Stop, req Requirement, latest map[[2]int]CertRecord, assessAgainst time.Time, approximate bool, expiringSoonWindow time.Duration) CellAssessment {
	cell := CellAssessment{
		StopSequence:        stop.Sequence,
		CompanyID:           stop.CompanyID,
		CertificationTypeID: req.CertificationTypeID,
		AssessedAgainst:     assessAgainst,
		Approximate:         approximate,
	}

	record, found := latest[[2]int{stop.CompanyID, req.CertificationTypeID}]
	if !found {
		cell.Status = StatusUnknown
		cell.Reason = "no confirmation record on file for this company and certification"
		return cell
	}
	cell.Status, cell.Reason = AssessRecordStatus(record, assessAgainst, expiringSoonWindow)
	cell.EvidenceSource = record.EvidenceSource
	if cell.Status == StatusExpired || cell.Status == StatusExpiringSoon || cell.Status == StatusValid {
		cell.ExpiresAt = record.ExpiresAt
	}
	return cell
}

// assessLegCell mirrors assessCell for a leg. A leg with no carrier
// assigned reports unknown for every requirement scoped to it — the same
// "no record to check" outcome a stop gets when its company has no
// confirmation on file, just one level earlier (there isn't even a
// company to look up yet).
func assessLegCell(leg Leg, req Requirement, latest map[[2]int]CertRecord, assessAgainst time.Time, approximate bool, expiringSoonWindow time.Duration) LegCellAssessment {
	cell := LegCellAssessment{
		LegSequence:         leg.Sequence,
		CarrierCompanyID:    leg.CarrierCompanyID,
		CertificationTypeID: req.CertificationTypeID,
		AssessedAgainst:     assessAgainst,
		Approximate:         approximate,
	}

	if leg.CarrierCompanyID == nil {
		cell.Status = StatusUnknown
		cell.Reason = "no carrier assigned to this leg"
		return cell
	}

	record, found := latest[[2]int{*leg.CarrierCompanyID, req.CertificationTypeID}]
	if !found {
		cell.Status = StatusUnknown
		cell.Reason = "no confirmation record on file for this carrier and certification"
		return cell
	}
	cell.Status, cell.Reason = AssessRecordStatus(record, assessAgainst, expiringSoonWindow)
	cell.EvidenceSource = record.EvidenceSource
	if cell.Status == StatusExpired || cell.Status == StatusExpiringSoon || cell.Status == StatusValid {
		cell.ExpiresAt = record.ExpiresAt
	}
	return cell
}

// latestRecordByCompanyAndType picks one record per (company, certification
// type) when several exist — e.g. a certificate renewed year over year.
// Preference: the record with the later issued_at; if either side lacks
// issued_at, the more recently-recorded row wins.
func latestRecordByCompanyAndType(records []CertRecord) map[[2]int]CertRecord {
	latest := make(map[[2]int]CertRecord)
	for _, r := range records {
		key := [2]int{r.CompanyID, r.CertificationTypeID}
		existing, ok := latest[key]
		if !ok || isMoreRecent(r, existing) {
			latest[key] = r
		}
	}
	return latest
}

func isMoreRecent(a, b CertRecord) bool {
	if a.IssuedAt != nil && b.IssuedAt != nil {
		return a.IssuedAt.After(*b.IssuedAt)
	}
	if a.IssuedAt != nil {
		return true
	}
	if b.IssuedAt != nil {
		return false
	}
	return a.RecordedAt.After(b.RecordedAt)
}

// computeStopETAs walks the lane's stops in Sequence order, accumulating
// each leg's ExpectedDurationHours to compute an expected arrival time per
// stop. The first (lowest-sequence) stop's ETA is assessmentDate itself —
// the lane's origin, reached at the moment of assessment. A stop is
// present in the returned map (value = its computed ETA) only when every
// leg between the origin and that stop has a duration set; a missing
// duration anywhere along the path makes that stop's ETA — and every
// later stop's — unresolvable, which is why a gap doesn't just affect one
// stop but propagates forward exactly the way a real missing lead time
// would (Блок 1 point 3: "don't substitute an average, don't count it as
// zero").
//
// Legs are matched to stops by ToStopSequence (round-2 schema: every leg
// already carries FromStopSequence/ToStopSequence — see lane_legs.go) —
// not by array position, so an out-of-order or sparse legs slice is
// handled the same as a well-formed one.
func computeStopETAs(stops []Stop, legs []Leg, assessmentDate time.Time) map[int]time.Time {
	sorted := make([]Stop, len(stops))
	copy(sorted, stops)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Sequence < sorted[j].Sequence })

	legByDestination := make(map[int]Leg, len(legs))
	for _, leg := range legs {
		legByDestination[leg.ToStopSequence] = leg
	}

	eta := make(map[int]time.Time, len(stops))
	for i, stop := range sorted {
		if i == 0 {
			eta[stop.Sequence] = assessmentDate
			continue
		}
		leg, hasLeg := legByDestination[stop.Sequence]
		fromETA, fromResolved := eta[leg.FromStopSequence]
		if !hasLeg || leg.ExpectedDurationHours == nil || !fromResolved {
			continue // leave this stop (and transitively, anything after it) out of the map entirely
		}
		eta[stop.Sequence] = fromETA.Add(time.Duration(*leg.ExpectedDurationHours * float64(time.Hour)))
	}
	return eta
}
