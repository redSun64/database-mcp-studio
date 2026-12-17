export interface Tenant {
  id: string;
  slug: string;
  name: string;
  description?: string;
  createdBy?: string;
  status: string;
  createdAt: string;
  updatedAt: string;
  counts?: { sources: number; tools: number; apps: number; endpoints: number };
  sourceCount?: number;
  toolCount?: number;
  appCount?: number;
  endpointCount?: number;
}

export interface SourceItem {
  needsConfiguration?: boolean;
  id: string;
  tenantId: string;
  name: string;
  type: string;
  config: Record<string, unknown>;
  enabled: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface ToolItem {
  id: string;
  tenantId: string;
  name: string;
  type: string;
  sourceName: string;
  description: string;
  configJson: string;
  authRequiredJson: string;
  uiResourceName: string;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface AppItem {
  id: string;
  tenantId: string;
  name: string;
  uri: string;
  type: string;
  mimeType: string;
  content: string;
  configJson: string;
  cspJson: string;
  prefersBorder?: boolean;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface PrebuiltToolBinding {
  sourceName: string;
  toolName: string;
  name?: string;
}

export interface PrebuiltToolDescriptor {
  toolName: string;
  type: string;
  label: string;
  category: "schema" | "query" | "diagnostics" | string;
  description: string;
  readOnly: boolean;
}

export interface EndpointItem {
  id: string;
  tenantId: string;
  slug: string;
  name: string;
  description: string;
  toolNamesJson: string;
  prebuiltToolsJson?: string;
  appNamesJson: string;
  authMode: "token" | "none";
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface EndpointTokenMeta {
  id: string;
  tenantId: string;
  endpointId: string;
  name: string;
  tokenPrefix: string;
  revokedAt?: string;
  expiresAt?: string;
  lastUsedAt?: string;
  createdAt: string;
}

export interface DeploymentItem {
  id: string;
  tenantId: string;
  version: number;
  status: string;
  snapshotJson: string;
  message: string;
  createdBy: string;
  createdAt: string;
}

export interface AuditLogItem {
  id: string;
  tenantId: string;
  endpointSlug: string;
  actor: string;
  action: string;
  targetType: string;
  targetId: string;
  status: string;
  durationMs: number;
  detailJson: string;
  createdAt: string;
}

export interface TableSchema {
  name: string;
  type: string;
  columns: {
    name: string;
    type: string;
    nullable: boolean;
    primary: boolean;
  }[];
}

export interface FieldSchema {
  name: string;
  title: string;
  type: "string" | "integer" | "boolean" | "text" | "array" | "json";
  required: boolean;
  secret?: boolean;
  placeholder?: string;
  default?: unknown;
  enum?: string[];
  description?: string;
}

export interface TypeDescriptor {
  sourceType?: string;
  type: string;
  label: string;
  category: "source" | "tool";
  description: string;
  fields: FieldSchema[];
}

