-- Formalizes the users table that initDB() previously created inline via
-- CREATE TABLE IF NOT EXISTS, so the schema is versioned from this point on.
CREATE TABLE IF NOT EXISTS users (
    id SERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    email TEXT UNIQUE,
    password TEXT NOT NULL
);
