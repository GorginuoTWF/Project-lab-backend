-- Etap 2 (feature/ui-fixes-and-route-estimate follow-up): a frozen snapshot
-- of a lane's compliance assessment at a point in time. Until now,
-- GET /api/lanes/{id}/risk-assessment was computed fresh on every call
-- with no record kept of what it said yesterday, or whether a "valid"
-- shipment was actually valid when it left, or became valid only in
-- hindsight. payload is the full riskAssessmentResponse JSON
-- (risk_assessment.go) as it existed at created_at — company, certification
-- type, status, reference number, issuing body, dates, has_document,
-- sha256 for every cell — so re-reading a snapshot later never reflects
-- later edits to company_certifications.
CREATE TABLE lane_assessments (
    id SERIAL PRIMARY KEY,
    lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    requested_by INTEGER REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    overall_status TEXT NOT NULL,
    payload JSONB NOT NULL
);

CREATE INDEX idx_lane_assessments_lane_id ON lane_assessments (lane_id, created_at DESC);
