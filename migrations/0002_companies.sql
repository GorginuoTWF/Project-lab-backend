-- A participant in the supply chain the product physically passes through.
CREATE TABLE companies (
    id SERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    country TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('manufacturer', 'warehouse', 'carrier', 'distributor')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
