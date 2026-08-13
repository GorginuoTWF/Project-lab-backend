-- Reference list of certification kinds a company can hold (GDP, GMP, ...).
CREATE TABLE certification_types (
    id SERIAL PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    issuing_body TEXT NOT NULL DEFAULT ''
);
