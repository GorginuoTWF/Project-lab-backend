-- Which certification types a product mandates along its route.
CREATE TABLE product_requirements (
    id SERIAL PRIMARY KEY,
    product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    certification_type_id INTEGER NOT NULL REFERENCES certification_types(id) ON DELETE CASCADE,
    UNIQUE (product_id, certification_type_id)
);
