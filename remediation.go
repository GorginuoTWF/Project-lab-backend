package main

import (
	"database/sql"
	"sort"
	"time"
)

// remediationCandidate is one alternative company that could replace a
// blocked (not_held/expired) cell's company at the same stop — the answer
// to "chem razblokirovat'" (Blok 1, round 3). Attached to
// riskAssessmentCell.Remediation, not exposed as a separate endpoint (the
// task's own item 5 says this explicitly).
type remediationCandidate struct {
	CompanyID   int     `json:"company_id"`
	CompanyName string  `json:"company_name"`
	City        string  `json:"city"`
	StorageType *string `json:"storage_type"`
	RankTier    string  `json:"rank_tier"` // "valid_with_document" | "expiring_soon"
	Reason      string  `json:"reason"`
}

// findRemediationCandidates looks for other companies in the SAME city as
// blockedCompanyID (excluding it) that hold certTypeID in a status the
// engine would call valid or expiring_soon as of assessAgainst — real,
// verifiable facts, nothing guessed. Ranked per the task's own rule: valid
// with a document first, expiring_soon last (never not_held/expired/unknown
// — those aren't real fixes; "valid without a document" can't happen here
// at all, since compliance/engine.go's own gate requires a document AND
// verification before a held record is ever valid/expiring_soon in the
// first place — see AssessRecordStatus).
//
// Deliberately does NOT filter by storage_type coverage against some
// "required handling regime": no table in this schema records what
// temperature/handling regime a lane or product actually requires (see
// migrations/0024's own comment) — matching against the blocked company's
// OWN storage_type would conflate "what this company happens to have" with
// "what's actually required" and risks silently rejecting a perfectly good
// candidate (or accepting a wrong one) based on an invented proxy.
// storage_type is still returned on every candidate as real, honest
// context for a human to weigh — it's surfaced, not used as a filter.
func findRemediationCandidates(db *sql.DB, blockedCompanyID, certTypeID int, assessAgainst time.Time, expiringSoonWindow time.Duration) ([]remediationCandidate, error) {
	var city sql.NullString
	if err := db.QueryRow("SELECT city FROM companies WHERE id=$1", blockedCompanyID).Scan(&city); err != nil {
		if err == sql.ErrNoRows {
			return []remediationCandidate{}, nil
		}
		return nil, err
	}
	if !city.Valid || city.String == "" {
		// Item 4: no city on file for the blocked company at all means
		// there is nothing to search by — an honest empty result, not an
		// error, and distinct from "searched and found nobody".
		return []remediationCandidate{}, nil
	}

	rows, err := db.Query(`
		SELECT c.id, c.name, c.city, c.storage_type,
		       cc.status, cc.expires_at, cc.document_path, cc.verified_at
		FROM companies c
		LEFT JOIN company_certifications cc
		  ON cc.company_id = c.id AND cc.certification_type_id = $1
		WHERE c.city = $2 AND c.id != $3`,
		certTypeID, city.String, blockedCompanyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := []remediationCandidate{}
	for rows.Next() {
		var companyID int
		var name, candidateCity string
		var storageType sql.NullString
		var status sql.NullString
		var expiresAt, verifiedAt sql.NullTime
		var documentPath sql.NullString
		if err := rows.Scan(&companyID, &name, &candidateCity, &storageType, &status, &expiresAt, &documentPath, &verifiedAt); err != nil {
			return nil, err
		}
		if !status.Valid || status.String != "held" {
			continue // no record, or an explicit not_held — neither is a fix
		}
		if !documentPath.Valid || !verifiedAt.Valid || !expiresAt.Valid {
			continue // "unknown" per compliance/engine.go's own gate — a claim, not evidence
		}
		if expiresAt.Time.Before(assessAgainst) {
			continue // expired — not a fix either
		}

		var st *string
		if storageType.Valid {
			st = &storageType.String
		}

		if expiresAt.Time.After(assessAgainst.Add(expiringSoonWindow)) {
			candidates = append(candidates, remediationCandidate{
				CompanyID: companyID, CompanyName: name, City: candidateCity, StorageType: st,
				RankTier: "valid_with_document",
				Reason:   "Holds this certification, valid and verified with a document on file.",
			})
		} else {
			candidates = append(candidates, remediationCandidate{
				CompanyID: companyID, CompanyName: name, City: candidateCity, StorageType: st,
				RankTier: "expiring_soon",
				Reason:   "Holds this certification, verified, but it expires soon — usable but worth double-checking before committing to it.",
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rankOrder := map[string]int{"valid_with_document": 0, "expiring_soon": 1}
	sort.SliceStable(candidates, func(i, j int) bool { return rankOrder[candidates[i].RankTier] < rankOrder[candidates[j].RankTier] })

	return candidates, nil
}

// remediationDecisionInput is the optional POST /api/lanes/{id}/assessments
// request body shape (Blok 1 item 7): "was the hint given and was it
// accepted or rejected" gets frozen into the snapshot alongside everything
// else, exactly like every other fact this endpoint captures. Either
// StopSequence or LegSequence is set, never both — mirrors how a cell is
// keyed elsewhere in this response.
type remediationDecisionInput struct {
	StopSequence        *int   `json:"stop_sequence"`
	LegSequence         *int   `json:"leg_sequence"`
	CertificationTypeID int    `json:"certification_type_id"`
	Decision            string `json:"decision"` // "accepted" | "rejected"
	ChosenCompanyID     *int   `json:"chosen_company_id"`
}

// remediationDecisionRecord is what actually gets written onto the matching
// cell in the frozen payload — a real, dated fact about what the person
// evaluating this lane did with the hint, not just whether one existed.
type remediationDecisionRecord struct {
	Decision        string `json:"decision"`
	ChosenCompanyID *int   `json:"chosen_company_id"`
}

var validRemediationDecisions = map[string]bool{"accepted": true, "rejected": true}

// applyRemediationDecisions mutates assessment's cells/legCells in place,
// attaching a RemediationDecision to whichever cell each input names —
// silently ignoring an input that doesn't match any real cell (a stale
// decision for a cell that's no longer blocked after a re-evaluation isn't
// an error, it's just no longer relevant to record).
func applyRemediationDecisions(assessment *riskAssessmentResponse, decisions []remediationDecisionInput) {
	for _, d := range decisions {
		if !validRemediationDecisions[d.Decision] {
			continue
		}
		record := &remediationDecisionRecord{Decision: d.Decision, ChosenCompanyID: d.ChosenCompanyID}
		if d.StopSequence != nil {
			for i := range assessment.Cells {
				if assessment.Cells[i].StopSequence == *d.StopSequence && assessment.Cells[i].CertificationTypeID == d.CertificationTypeID {
					assessment.Cells[i].RemediationDecision = record
				}
			}
		}
		if d.LegSequence != nil {
			for i := range assessment.LegCells {
				if assessment.LegCells[i].LegSequence == *d.LegSequence && assessment.LegCells[i].CertificationTypeID == d.CertificationTypeID {
					assessment.LegCells[i].RemediationDecision = record
				}
			}
		}
	}
}
