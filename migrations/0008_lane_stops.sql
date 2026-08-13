-- Ordered stops a lane passes through. expected_arrival is nullable —
-- the compliance engine falls back to the lane's planned_departure_date
-- and marks the assessment as approximate when it's missing.
CREATE TABLE lane_stops (
    id SERIAL PRIMARY KEY,
    lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL,
    company_id INTEGER NOT NULL REFERENCES companies(id),
    expected_arrival DATE,
    UNIQUE (lane_id, sequence)
);

CREATE INDEX idx_lane_stops_lane ON lane_stops (lane_id);
