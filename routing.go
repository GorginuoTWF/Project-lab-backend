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
		case "assessments":
			// /api/lanes/{id}/assessments (Этап 2) — POST freezes a
			// snapshot, GET lists them. Owner-scoped like every other lane
			// sub-resource, no additional role requirement.
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet:  listLaneAssessments,
				http.MethodPost: createLaneAssessment,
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
		case "risk-assessment":
			// /api/lanes/{id}/risk-assessment/export?format=csv (Этап 5)
			if parts[2] == "export" {
				dispatchByMethod(map[string]http.HandlerFunc{
					http.MethodGet: exportLaneRiskAssessmentCSV,
				})(w, r)
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

// dispatchCompanyCertificationSubroute handles everything under
// "/api/company-certifications/" that isn't the bare "/{id}" resource:
// "/{id}/document" and "/{id}/verify", mirroring dispatchLaneSubroute's
// shape-then-method dispatch. Write actions (PUT/DELETE on the bare
// resource, POST .../document, POST .../verify) are role-gated to
// auditor_qa/admin — see requireRole and the Task 4 hardening comment on
// the top-level "/api/company-certifications" route in main.go, extended
// to document upload in Этап 1 (feature/ui-fixes-and-route-estimate
// follow-up: attaching a document is itself a compliance-evidence write,
// not meaningfully different from creating the record it attaches to).
// Reading and document download stay open to any authenticated user.
func dispatchCompanyCertificationSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/company-certifications/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")

	switch len(parts) {
	case 1:
		// /api/company-certifications/{id}
		dispatchByMethod(map[string]http.HandlerFunc{
			http.MethodGet:    getCompanyCertification,
			http.MethodPut:    requireRole("auditor_qa", "admin")(updateCompanyCertification),
			http.MethodDelete: requireRole("auditor_qa", "admin")(deleteCompanyCertification),
		})(w, r)
	case 2:
		switch parts[1] {
		case "document":
			// /api/company-certifications/{id}/document
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet:  serveCertificationDocument,
				http.MethodPost: requireRole("auditor_qa", "admin")(uploadCertificationDocument),
			})(w, r)
		case "verify":
			// /api/company-certifications/{id}/verify
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodPost: requireRole("auditor_qa", "admin")(verifyCompanyCertification),
			})(w, r)
		default:
			http.NotFound(w, r)
		}
	case 3:
		// /api/company-certifications/{id}/document/integrity (Этап 3) —
		// same access level as the document itself (any authenticated
		// user), since this is a read-only diagnostic, not a write.
		if parts[1] == "document" && parts[2] == "integrity" {
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet: checkCertificationDocumentIntegrity,
			})(w, r)
			return
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

// dispatchAssessmentSubroute handles "/api/assessments/{id}" (the
// snapshot itself) and "/api/assessments/{id}/export" (Этап 5, CSV
// export of that snapshot's frozen payload) — same shape-then-method
// pattern as every other nested resource above.
func dispatchAssessmentSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/assessments/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	parts := strings.Split(trimmed, "/")

	switch len(parts) {
	case 1:
		// /api/assessments/{id}
		dispatchByMethod(map[string]http.HandlerFunc{
			http.MethodGet: getLaneAssessment,
		})(w, r)
	case 2:
		if parts[1] == "export" {
			// /api/assessments/{id}/export?format=csv
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet: exportLaneAssessmentCSV,
			})(w, r)
			return
		}
		if parts[1] == "diff" {
			// /api/assessments/{id}/diff?against={otherId} (Blok 2, round 3)
			dispatchByMethod(map[string]http.HandlerFunc{
				http.MethodGet: getLaneAssessmentDiff,
			})(w, r)
			return
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}
