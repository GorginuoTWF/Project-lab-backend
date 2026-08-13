-- product_id is not in the task's literal table list but is added here:
-- GET /api/lanes/{id}/risk-assessment needs to know which product's
-- requirements to check against, and a lane without a product has nothing
-- to assess. Nullable so a lane can exist before a product is assigned.
CREATE TABLE lanes (
    id SERIAL PRIMARY KEY,
    owner_id INTEGER NOT NULL REFERENCES users(id),
    product_id INTEGER REFERENCES products(id),
    planned_departure_date DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_lanes_owner ON lanes (owner_id);
