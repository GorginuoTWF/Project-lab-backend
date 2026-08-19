package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Lanes (and, through them, lane_stops) are the one owner-scoped entity in
// this feature — every handler here filters by the requireAuth-provided
// user id, the same pattern the pre-existing /api/users endpoints don't
// use (they have no owner concept) but /api/me does.

// PlannedDepartureDate is nullable (Блок 1, round 2: the UI no longer
// collects a departure date at all — see migrations/
// 0023_nullable_dates_and_duration.sql). The compliance-assessment path
// (risk_assessment.go) never reads this field; it's kept purely so
// existing lanes/callers that still set it don't lose the value.
type Lane struct {
	ID                   int     `json:"id"`
	OwnerID              int     `json:"owner_id"`
	ProductID            *int    `json:"product_id"`
	PlannedDepartureDate *string `json:"planned_departure_date"`
}

type LaneStop struct {
	ID              int     `json:"id"`
	LaneID          int     `json:"lane_id"`
	Sequence        int     `json:"sequence"`
	CompanyID       int     `json:"company_id"`
	ExpectedArrival *string `json:"expected_arrival"`
}

func listLanes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	rows, err := db.Query("SELECT id, owner_id, product_id, planned_departure_date FROM lanes WHERE owner_id=$1 ORDER BY id", userID)
	if err != nil {
		serverError(w, "listLanes query", err)
		return
	}
	defer rows.Close()

	lanes := []Lane{}
	for rows.Next() {
		lane, err := scanLane(rows)
		if err != nil {
			serverError(w, "listLanes scan", err)
			return
		}
		lanes = append(lanes, lane)
	}
	json.NewEncoder(w).Encode(lanes)
}

func createLane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)

	var lane Lane
	if err := json.NewDecoder(r.Body).Decode(&lane); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	// Блок 1 (round 2): planned_departure_date is optional — the UI no
	// longer collects it. Still validated when a caller does send one, so
	// a malformed value never silently reaches the database.
	if lane.PlannedDepartureDate != nil {
		if _, err := time.Parse(dateLayout, *lane.PlannedDepartureDate); err != nil {
			http.Error(w, "planned_departure_date must be YYYY-MM-DD", http.StatusBadRequest)
			return
		}
	}

	lane.OwnerID = userID
	err := db.QueryRow(
		"INSERT INTO lanes(owner_id, product_id, planned_departure_date) VALUES($1, $2, $3) RETURNING id",
		userID, lane.ProductID, lane.PlannedDepartureDate,
	).Scan(&lane.ID)
	if err != nil {
		serverError(w, "createLane insert", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(lane)
}

func getLane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	id, err := parseIDFromPath(r.URL.Path, "/api/lanes/")
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	row := db.QueryRow("SELECT id, owner_id, product_id, planned_departure_date FROM lanes WHERE id=$1 AND owner_id=$2", id, userID)
	lane, err := scanLane(row)
	if err != nil {
		if err == sql.ErrNoRows {
			http.Error(w, "Lane not found", http.StatusNotFound)
			return
		}
		serverError(w, "getLane query", err)
		return
	}
	json.NewEncoder(w).Encode(lane)
}

func updateLane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	id, err := parseIDFromPath(r.URL.Path, "/api/lanes/")
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	var lane Lane
	if err := json.NewDecoder(r.Body).Decode(&lane); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if lane.PlannedDepartureDate != nil {
		if _, err := time.Parse(dateLayout, *lane.PlannedDepartureDate); err != nil {
			http.Error(w, "planned_departure_date must be YYYY-MM-DD", http.StatusBadRequest)
			return
		}
	}

	result, err := db.Exec(
		"UPDATE lanes SET product_id=$1, planned_departure_date=$2 WHERE id=$3 AND owner_id=$4",
		lane.ProductID, lane.PlannedDepartureDate, id, userID,
	)
	if err != nil {
		serverError(w, "updateLane exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}
	lane.ID = id
	lane.OwnerID = userID
	json.NewEncoder(w).Encode(lane)
}

func deleteLane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	id, err := parseIDFromPath(r.URL.Path, "/api/lanes/")
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}
	result, err := db.Exec("DELETE FROM lanes WHERE id=$1 AND owner_id=$2", id, userID)
	if err != nil {
		serverError(w, "deleteLane exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func scanLane(row rowScanner) (Lane, error) {
	var lane Lane
	var productID sql.NullInt64
	var departure sql.NullTime
	if err := row.Scan(&lane.ID, &lane.OwnerID, &productID, &departure); err != nil {
		return Lane{}, err
	}
	if productID.Valid {
		id := int(productID.Int64)
		lane.ProductID = &id
	}
	if departure.Valid {
		s := departure.Time.Format(dateLayout)
		lane.PlannedDepartureDate = &s
	}
	return lane, nil
}

// ── lane stops, nested under a lane the caller must own ─────────────────

// laneOwnedByUser confirms the lane exists and belongs to userID before any
// lane_stops operation touches it — otherwise a stop could be attached to,
// read from, or removed from someone else's lane just by guessing its id.
func laneOwnedByUser(laneID, userID int) (bool, error) {
	var exists bool
	err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM lanes WHERE id=$1 AND owner_id=$2)", laneID, userID).Scan(&exists)
	return exists, err
}

func listLaneStops(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, err := laneIDFromStopsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "listLaneStops ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	rows, err := db.Query("SELECT id, lane_id, sequence, company_id, expected_arrival FROM lane_stops WHERE lane_id=$1 ORDER BY sequence", laneID)
	if err != nil {
		serverError(w, "listLaneStops query", err)
		return
	}
	defer rows.Close()

	stops := []LaneStop{}
	for rows.Next() {
		stop, err := scanLaneStop(rows)
		if err != nil {
			serverError(w, "listLaneStops scan", err)
			return
		}
		stops = append(stops, stop)
	}
	json.NewEncoder(w).Encode(stops)
}

func createLaneStop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, err := laneIDFromStopsPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "createLaneStop ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	var stop LaneStop
	if err := json.NewDecoder(r.Body).Decode(&stop); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if stop.CompanyID == 0 {
		http.Error(w, "company_id is required", http.StatusBadRequest)
		return
	}
	if stop.ExpectedArrival != nil {
		if _, err := time.Parse(dateLayout, *stop.ExpectedArrival); err != nil {
			http.Error(w, "expected_arrival must be YYYY-MM-DD", http.StatusBadRequest)
			return
		}
	}

	stop.LaneID = laneID
	err = db.QueryRow(
		"INSERT INTO lane_stops(lane_id, sequence, company_id, expected_arrival) VALUES($1, $2, $3, $4) RETURNING id",
		laneID, stop.Sequence, stop.CompanyID, stop.ExpectedArrival,
	).Scan(&stop.ID)
	if err != nil {
		if strings.Contains(err.Error(), "unique constraint") {
			http.Error(w, "A stop with this sequence already exists on this lane", http.StatusConflict)
			return
		}
		serverError(w, "createLaneStop insert", err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(stop)
}

func deleteLaneStop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	userID, _ := r.Context().Value(userIDContextKey).(int)
	laneID, stopID, err := laneAndStopIDFromPath(r.URL.Path)
	if err != nil {
		http.Error(w, "Invalid lane or stop ID", http.StatusBadRequest)
		return
	}

	owned, err := laneOwnedByUser(laneID, userID)
	if err != nil {
		serverError(w, "deleteLaneStop ownership check", err)
		return
	}
	if !owned {
		http.Error(w, "Lane not found", http.StatusNotFound)
		return
	}

	result, err := db.Exec("DELETE FROM lane_stops WHERE id=$1 AND lane_id=$2", stopID, laneID)
	if err != nil {
		serverError(w, "deleteLaneStop exec", err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		http.Error(w, "Lane stop not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func scanLaneStop(row rowScanner) (LaneStop, error) {
	var stop LaneStop
	var expectedArrival sql.NullTime
	if err := row.Scan(&stop.ID, &stop.LaneID, &stop.Sequence, &stop.CompanyID, &expectedArrival); err != nil {
		return LaneStop{}, err
	}
	if expectedArrival.Valid {
		s := expectedArrival.Time.Format(dateLayout)
		stop.ExpectedArrival = &s
	}
	return stop, nil
}

// laneIDFromStopsPath extracts {id} from "/api/lanes/{id}/stops".
func laneIDFromStopsPath(path string) (int, error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || parts[1] != "stops" {
		return 0, sql.ErrNoRows
	}
	return strconv.Atoi(parts[0])
}

// laneAndStopIDFromPath extracts {id} and {stopId} from
// "/api/lanes/{id}/stops/{stopId}".
func laneAndStopIDFromPath(path string) (laneID int, stopID int, err error) {
	trimmed := strings.TrimPrefix(path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 3 || parts[1] != "stops" {
		return 0, 0, sql.ErrNoRows
	}
	laneID, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, err
	}
	stopID, err = strconv.Atoi(parts[2])
	if err != nil {
		return 0, 0, err
	}
	return laneID, stopID, nil
}
