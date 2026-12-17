-- +goose Up
CREATE TABLE agent_keys (
 id TEXT PRIMARY KEY,
 tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
 name TEXT NOT NULL,
 digest TEXT NOT NULL UNIQUE,
 test_source TEXT NOT NULL DEFAULT '',
 created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_agent_keys_tenant ON agent_keys(tenant_id);

-- +goose Down
DROP TABLE agent_keys;
