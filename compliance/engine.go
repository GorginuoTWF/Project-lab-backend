// Package compliance computes certificate compliance status for a lane's
// stops, independent of HTTP or the database. It only ever reasons about
// values passed in — no queries happen in here.
package compliance

import "time"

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
}

// Stop is one lane_stops row. ExpectedArrival is nil when it hasn't been
// recorded yet.
type Stop struct {
	Sequence        int
	CompanyID       int
	ExpectedArrival *time.Time
}

// Requirement is one product_requirements row.
type Requirement struct {
	CertificationTypeID int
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
	Approximate         bool      // true when the stop had no expected_arrival and the lane's departure date was used instead
}

// Summary aggregates a lane's cells. UnknownCount is tracked separately
// from CountByStatus's other entries on purpose — callers must not fold it
// into either a "good" or "bad" reading (see the package doc above).
type Summary struct {
	CountByStatus     map[Status]int
	WorstStopSequence *int // nil if no stop reached expiring_soon/expired/not_held
	WorstStatus       Status
	UnknownCount      int
	TotalCells        int
}

// Assessment is the full result of AssessLane.
type Assessment struct {
	Cells   []CellAssessment
	Summary Summary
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
// assessedAgainst per stop is ExpectedArrival when present; otherwise it
// falls back to plannedDeparture and the cell is marked Approximate.
func AssessLane(stops []Stop, requirements []Requirement, records []CertRecord, plannedDeparture time.Time, expiringSoonWindow time.Duration) Assessment {
	latest := latestRecordByCompanyAndType(records)

	cells := make([]CellAssessment, 0, len(stops)*len(requirements))
	counts := make(map[Status]int)
	var worstSeq *int
	worstStatus := StatusValid

	for _, stop := range stops {
		assessAgainst := plannedDeparture
		approximate := true
		if stop.ExpectedArrival != nil {
			assessAgainst = *stop.ExpectedArrival
			approximate = false
		}

		for _, req := range requirements {
			cell := assessCell(stop, req, latest, assessAgainst, approximate, expiringSoonWindow)
			cells = append(cells, cell)
			counts[cell.Status]++

			if cell.Status == StatusUnknown {
				continue
			}
			if severity[cell.Status] > severity[worstStatus] {
				worstStatus = cell.Status
				seq := stop.Sequence
				worstSeq = &seq
			}
		}
	}

	return Assessment{
		Cells: cells,
		Summary: Summary{
			CountByStatus:     counts,
			WorstStopSequence: worstSeq,
			WorstStatus:       worstStatus,
			UnknownCount:      counts[StatusUnknown],
			TotalCells:        len(cells),
		},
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
	switch {
	case !found:
		cell.Status = StatusUnknown
		cell.Reason = "no confirmation record on file for this company and certification"
	case !record.Held:
		cell.Status = StatusNotHeld
		cell.Reason = "confirmed: company does not hold this certification"
		cell.EvidenceSource = record.EvidenceSource
	case record.ExpiresAt == nil:
		cell.Status = StatusUnknown
		cell.Reason = "certification is on file but has no recorded expiry date"
		cell.EvidenceSource = record.EvidenceSource
	case record.ExpiresAt.Before(assessAgainst):
		cell.Status = StatusExpired
		cell.Reason = "expires before this stop's arrival date"
		cell.ExpiresAt = record.ExpiresAt
		cell.EvidenceSource = record.EvidenceSource
	case !record.ExpiresAt.After(assessAgainst.Add(expiringSoonWindow)):
		cell.Status = StatusExpiringSoon
		cell.Reason = "still valid on arrival but expires within the warning window afterward"
		cell.ExpiresAt = record.ExpiresAt
		cell.EvidenceSource = record.EvidenceSource
	default:
		cell.Status = StatusValid
		cell.Reason = "covers the arrival date with a comfortable margin"
		cell.ExpiresAt = record.ExpiresAt
		cell.EvidenceSource = record.EvidenceSource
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
