-- +goose Up
-- Unified product identity and per-source operation policy. Existing rows keep
-- working: product_id falls back to type and an empty policy allows every
-- operation supported by the product (legacy behavior).
ALTER TABLE sources ADD COLUMN product_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sources ADD COLUMN policy_json TEXT NOT NULL DEFAULT '{}';
