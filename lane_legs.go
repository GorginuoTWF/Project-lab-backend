package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// LaneLeg is one lane_legs row — the transport connecting FromStopSequence
// and ToStopSequence (see migrations/0014_lane_legs.sql for why sequences,
// not lane_stops.id). CarrierCompanyID is nil when no carrier has been
// assigned yet; the compliance engine treats that as unknown, not an error.
// ExpectedDurationHours is nullable (Блок 1, round 2 — see migrations/
// 0023_nullable_dates_and_duration.sql): "not set" must be distinguishable
// from an explicit 0 hours, which a NOT NULL DEFAULT 0 column could never
// represent. ExpectedArrival stays for backward compatibility but is no
// longer read by the compliance-assessment path (risk_assessment.go) —
// see that file's loadLaneLegsForAssessment.
type LaneLeg struct {
	ID                    int      `json:"id"`
	LaneID                int      `json:"lane_id"`
	Sequence              int      `json:"sequence"`
	FromStopSequence      int      `json:"from_stop_sequence"`
	ToStopSequence        int      `json:"to_stop_sequence"`
	CarrierCompanyID      *int     `json:"carrier_company_id"`
	TransportMode         string   `json:"transport_mode"`
	ExpectedDurationHours *float64 `json:"expected_duration_hours"`
	ExpectedArrival       *string  `json:"expected_arrival"`
}

func listLaneLegs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, err := laneIDFromLegsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "listLaneLegs ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	rows, err := db.Query(`SELECT id, lane_id, sequence, from_stop_sequence, to_stop_sequence,
	                               carrier_company_id, transport_mode, expected_duration_hours, expected_arrival
	                        FROM lane_legs WHERE lane_id=$1 ORDER BY sequence`, laneID)
	if err != nil {
		serverError(w, "listLaneLegs query", err)
		return
	}
	defer rows.Close()

	legs := []LaneLeg{}
	for rows.Next() {
		leg, err := scanLaneLeg(rows)
		if err != nil {
			serverError(w, "listLaneLegs scan", err)
			return
		}
		legs = append(legs, leg)
	}
	json.NewEncoder(w).Encode(legs)
}

func createLaneLeg(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, err := laneIDFromLegsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "createLaneLeg ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	var leg LaneLeg
	if err := json.NewDecoder(r.Body).Decode(&leg); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if leg.FromStopSequence == 0 || leg.ToStopSequence == 0 {
		http.Error(w, "from_stop_sequence and to_stop_sequence are required", http.StatusBadRequest)
		return
	}
	if leg.ExpectedArrival != nil {
		if _, err := time.Parse(dateLayout, *leg.ExpectedArrival); err != nil {
			http.Error(w, "expected_arrival must be YYYY-MM-DD", http.StatusBadRequest)
			return
		}
	}

	leg.LaneID = laneID
	err = db.QueryRow(
		`INSERT INTO lane_legs(lane_id, sequence, from_stop_sequence, to_stop_sequence, carrier_company_id, transport_mode, expected_duration_hours, expected_arrival)
		 VALUES($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		laneID, leg.Sequence, leg.FromStopSequence, leg.ToStopSequence, leg.CarrierCompanyID, leg.TransportMode, leg.ExpectedDurationHours, leg.ExpectedArrival,
	).Scan(&leg.ID)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "A leg with this sequence already exists on this lane", http.StatusConflict)
			return
		}
		serverError(w, "createLaneLeg insert", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(leg)
}

func deleteLaneLeg(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, legID, err := laneAndLegIDFromPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane or leg ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "deleteLaneLeg ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	result, err := db.Exec("DELETE FROM lane_legs WHERE id=$1 AND lane_id=$2", legID, laneID)
	if err != nil {
		serverError(w, "deleteLaneLeg exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Lane leg not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func scanLaneLeg(row rowScanner) (LaneLeg, error) {
	var leg LaneLeg
	var carrierCompanyID sql.NullInt64
	var expectedArrival sql.NullTime
	if err := row.Scan(
		&leg.ID, &leg.LaneID, &leg.Sequence, &leg.FromStopSequence, &leg.ToStopSequence,
		&carrierCompanyID, &leg.TransportMode, &leg.ExpectedDurationHours, &expectedArrival,
	); err != nil {
		return LaneLeg{}, err
	}
	if carrierCompanyID.Valid {
		id := int(carrierCompanyID.Int64)
		leg.CarrierCompanyID = &id
	}
	if expectedArrival.Valid {
		s := expectedArrival.Time.Format(dateLayout)
		leg.ExpectedArrival = &s
	}
	return leg, nil
}

// laneIDFromLegsPath extracts {id} from "/api/lanes/{id}/legs".
func laneIDFromLegsPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || parts[1] != "legs" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}

// laneAndLegIDFromPath extracts {id} and {legId} from
// "/api/lanes/{id}/legs/{legId}".
func laneAndLegIDFromPath(path string) (laneID int, legID int, err error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 3 || parts[1] != "legs" {
		return 0, 0, sql.ErrNoRows
	}
	laneID, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, err
	}
	legID, err = strconv.Atoi(parts[2])
	if err != nil {
		return 0, 0, err
	}
	return laneID, legID, nil
}
