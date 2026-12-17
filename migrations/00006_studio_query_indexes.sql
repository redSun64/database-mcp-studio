-- +goose Up
CREATE INDEX IF NOT EXISTS idx_deployments_tenant_status_version ON deployments(tenant_id, status, version);
CREATE INDEX IF NOT EXISTS idx_endpoint_tokens_tenant_endpoint ON endpoint_tokens(tenant_id, endpoint_id);
CREATE INDEX IF NOT EXISTS idx_workspace_api_keys_workspace_revoked ON workspace_api_keys(workspace_id, revoked_at);
CREATE INDEX IF NOT EXISTS idx_tools_tenant_source ON tools(tenant_id, source_name);

-- +goose Down
DROP INDEX IF EXISTS idx_tools_tenant_source;
DROP INDEX IF EXISTS idx_workspace_api_keys_workspace_revoked;
DROP INDEX IF EXISTS idx_endpoint_tokens_tenant_endpoint;
DROP INDEX IF EXISTS idx_deployments_tenant_status_version;
