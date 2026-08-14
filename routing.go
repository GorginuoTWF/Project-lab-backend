package main

import (
	"net/http"
	"strings"
)

// dispatchByMethod picks a handler by HTTP method for routes that don't
// need path-shape dispatch — the same switch-on-r.Method pattern already
// used inline for /api/users, factored out so it isn't retyped for every
// new resource.
func dispatchByMethod(byMethod map[string]http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if handler, ok := byMethod[r.Method]; ok {
			handler(w, r)
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// dispatchLaneSubroute handles everything under "/api/lanes/" that isn't
// the bare collection route: "/{id}", "/{id}/stops", "/{id}/stops/{stopId}",
// "/{id}/legs", "/{id}/legs/{legId}", and "/{id}/risk-assessment" all share
// this prefix and need to be told apart by shape before method dispatch
// can happen.
func dispatchLaneSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/lanes/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")

	switch len(parts) {
	case 1:
		// /api/lanes/{id}
		dispatchByMethod(map[string]http.HandlerFunc{
			http.MethodGet:    getLane,
			http.MethodPut:    updateLane,
			http.MethodDelete: deleteLane,
		})(w, r)
	case 2:
		switch parts[1] {
		case "stops":
			// /api/lanes/{id}/stops
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet:  listLaneStops,
				http.MethodPost: createLaneStop,
			})(w, r)
		case "legs":
			// /api/lanes/{id}/legs
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet:  listLaneLegs,
				http.MethodPost: createLaneLeg,
			})(w, r)
		case "risk-assessment":
			// /api/lanes/{id}/risk-assessment
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet: getLaneRiskAssessment,
			})(w, r)
		default:
			http.NotFound(w, r)
		}
	case 3:
		switch parts[1] {
		case "stops":
			// /api/lanes/{id}/stops/{stopId}
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodDelete: deleteLaneStop,
			})(w, r)
		case "legs":
			// /api/lanes/{id}/legs/{legId}
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodDelete: deleteLaneLeg,
			})(w, r)
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

// dispatchCompanyCertificationSubroute handles everything under
// "/api/company-certifications/" that isn't the bare "/{id}" resource:
// currently just "/{id}/document", mirroring dispatchLaneSubroute's
// shape-then-method dispatch.
func dispatchCompanyCertificationSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/company-certifications/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")

	switch len(parts) {
	case 1:
		// /api/company-certifications/{id}
		dispatchByMethod(map[string]http.HandlerFunc{
			http.MethodGet:    getCompanyCertification,
			http.MethodPut:    updateCompanyCertification,
			http.MethodDelete: deleteCompanyCertification,
		})(w, r)
	case 2:
		if parts[1] != "document" {
			http.NotFound(w, r)
			return
		}
		// /api/company-certifications/{id}/document
		dispatchByMethod(map[string]http.HandlerFunc{
			http.MethodGet:  serveCertificationDocument,
			http.MethodPost: uploadCertificationDocument,
		})(w, r)
	default:
		http.NotFound(w, r)
	}
}
