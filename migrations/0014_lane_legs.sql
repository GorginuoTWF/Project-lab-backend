-- A lane so far only knew about stops (points the shipment sits at).
-- The company that physically moves the cargo *between* two stops was
-- nowhere in the model — feature/carrier-compliance adds it as a first-
-- class participant, checked against certifications exactly like a stop's
-- company is.
--
-- from_stop_sequence/to_stop_sequence reference lane_stops.sequence (not
-- lane_stops.id) — consistent with the rest of this codebase, which
-- already exposes stops by sequence everywhere a caller needs to refer to
-- one (risk-assessment cells key on stop_sequence, not a stop id). A plain
-- FK to lane_stops.id would work too, but would be the only place in this
-- API surface that made a caller track a stop's row id instead of its
-- sequence number.
--
-- carrier_company_id is nullable — a leg can exist (physically, someone
-- has to be assigned eventually) before a carrier has been picked, the
-- same "not yet known" state a stop's company_id does NOT allow (company_id
-- is NOT NULL there) because a stop can't exist without *a* company at all,
-- whereas a leg's carrier is filled in after the leg itself is planned.
-- The compliance engine treats a legless carrier as `unknown`, not an error
-- (see compliance/engine.go's assessLegCell).
--
-- expected_arrival is set by the same caller that creates the leg (the
-- frontend computes it from cumulative leg durations — see Stage 5 of
-- CARRIER_COMPLIANCE_PROMPT.md) rather than recomputed here, mirroring how
-- lane_stops.expected_arrival already works. NULL falls back to the lane's
-- planned_departure_date with the cell marked approximate, same as stops.
CREATE TABLE lane_legs (
    id SERIAL PRIMARY KEY,
    lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL,
    from_stop_sequence INTEGER NOT NULL,
    to_stop_sequence INTEGER NOT NULL,
    carrier_company_id INTEGER REFERENCES companies(id),
    transport_mode TEXT NOT NULL DEFAULT '',
    expected_duration_hours NUMERIC NOT NULL DEFAULT 0,
    expected_arrival DATE,
    UNIQUE (lane_id, sequence)
);

CREATE INDEX idx_lane_legs_lookup ON lane_legs (lane_id, sequence);
