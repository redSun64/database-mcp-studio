import type {
  AppItem,
  AuditLogItem,
  DeploymentItem,
  EndpointItem,
  EndpointTokenMeta,
  PrebuiltToolBinding,
  PrebuiltToolDescriptor,
  SourceItem,
  TableSchema,
  Tenant,
  ToolItem,
  TypeDescriptor,
} from "@toolbox-studio/shared";

const ADMIN_TOKEN_KEY = "toolbox_studio_admin_token";

export function getAdminToken(): string {
  return localStorage.getItem(ADMIN_TOKEN_KEY) ?? "";
}

export function setAdminToken(token: string) {
  if (token) {
    localStorage.setItem(ADMIN_TOKEN_KEY, token);
  } else {
    localStorage.removeItem(ADMIN_TOKEN_KEY);
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type") && init?.body && !(init.body instanceof FormData)) {
    headers.set("Content-Type", "application/json");
  }
  const token = getAdminToken();
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }
  const resp = await fetch(`/api/v1${path}`, { ...init, headers });
  if (resp.status === 204) {
    return undefined as T;
  }
  const text = await resp.text();
  let data: unknown = undefined;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    data = text;
  }
  if (!resp.ok) {
    const errMsg =
      typeof data === "object" && data !== null && "error" in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${resp.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

export const api = {
  draft: (tenant: string) => request<{ revision: string; yaml: string }>(`/tenants/${tenant}/draft`),
  editDraft: (tenant: string, body: FormData, preview: boolean) =>
    request<{ revision: string; changes: { action: string; kind: string; name: string }[] }>(
      `/tenants/${tenant}/draft?preview=${preview}`,
      { method: "POST", body },
    ),
  agents: (tenant: string) =>
    request<{ id: string; name: string; testSource: string }[]>(`/tenants/${tenant}/agents`),
  issueAgent: (tenant: string, name: string, testSource: string) =>
    request<{ token: string }>(`/tenants/${tenant}/agents`, {
      method: "POST",
      body: JSON.stringify({ name, testSource }),
    }),
  revokeAgent: (tenant: string, id: string) =>
    request<void>(`/tenants/${tenant}/agents/${id}`, { method: "DELETE" }),

  getSchemas: () =>
    request<{
      sources: TypeDescriptor[];
      tools: TypeDescriptor[];
      prebuiltTools?: Record<string, PrebuiltToolDescriptor[]>;
    }>("/meta/schemas"),

  listTenants: () => request<{ items: Tenant[] }>("/tenants").then((r) => r.items),
  createTenant: (body: { slug: string; name: string }) =>
    request<Tenant>("/tenants", { method: "POST", body: JSON.stringify(body) }),

  listSources: (tenant: string) =>
    request<{ items: SourceItem[] }>(`/tenants/${tenant}/sources`).then((r) => r.items),
  testSource: (tenant: string, body: { name: string; type: string; config: Record<string, unknown> }) =>
    request<{ ok: boolean; latencyMs?: number; error?: string }>(`/tenants/${tenant}/sources/test`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  testStoredSource: (tenant: string, name: string) =>
    request<{ ok: boolean; latencyMs?: number; error?: string }>(
      `/tenants/${tenant}/sources/${encodeURIComponent(name)}/test`,
      { method: "POST" },
    ),
  upsertSource: (
    tenant: string,
    version: string,
    body: { name: string; type: string; config: Record<string, unknown>; enabled?: boolean },
  ) =>
    request<SourceItem>(`/tenants/${tenant}/sources`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  deleteSource: (tenant: string, name: string) =>
    request<void>(`/tenants/${tenant}/sources/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),
  getSourceSchema: (tenant: string, name: string) =>
    request<{ source: string; supported: boolean; tables: TableSchema[] }>(
      `/tenants/${tenant}/sources/${encodeURIComponent(name)}/schema`,
    ),

  listTools: (tenant: string) => request<{ items: ToolItem[] }>(`/tenants/${tenant}/tools`).then((r) => r.items),
  upsertTool: (
    tenant: string,
    version: string,
    body: {
      name: string;
      type: string;
      sourceName: string;
      description: string;
      config: Record<string, unknown>;
      authRequired?: string[];
      uiResourceName?: string;
      enabled?: boolean;
    },
  ) =>
    request<ToolItem>(`/tenants/${tenant}/tools`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  debugTool: (
    tenant: string,
    body: {
      name: string;
      type: string;
      sourceName: string;
      description?: string;
      config: Record<string, unknown>;
      arguments?: Record<string, unknown>;
    },
  ) =>
    request<{ ok: boolean; result?: unknown; error?: string; durationMs: number }>(
      `/tenants/${tenant}/tools/debug`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  deleteTool: (tenant: string, name: string) =>
    request<void>(`/tenants/${tenant}/tools/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),

  listApps: (tenant: string) => request<{ items: AppItem[] }>(`/tenants/${tenant}/apps`).then((r) => r.items),
  deleteApp: (tenant: string, name: string) =>
    request<void>(`/tenants/${tenant}/apps/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),

  listEndpoints: (tenant: string) =>
    request<{ items: EndpointItem[] }>(`/tenants/${tenant}/endpoints`).then((r) => r.items),
  upsertEndpoint: (
    tenant: string,
    version: string,
    body: {
      slug: string;
      name: string;
      description: string;
      toolNames: string[];
      prebuiltTools?: PrebuiltToolBinding[];
      appNames: string[];
      authMode: "token" | "none";
      enabled?: boolean;
    },
  ) =>
    request<EndpointItem>(`/tenants/${tenant}/endpoints`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  deleteEndpoint: (tenant: string, slug: string) =>
    request<void>(`/tenants/${tenant}/endpoints/${encodeURIComponent(slug)}`, {
      method: "DELETE",
    }),
  playgroundCall: (tenant: string, slug: string, rpcPayload: Record<string, unknown>) =>
    request<Record<string, unknown>>(`/tenants/${tenant}/endpoints/${slug}/playground`, {
      method: "POST",
      body: JSON.stringify(rpcPayload),
    }),

  listTokens: (tenant: string, slug: string) =>
    request<{ items: EndpointTokenMeta[] }>(`/tenants/${tenant}/endpoints/${slug}/tokens`).then((r) => r.items),
  createToken: (tenant: string, slug: string, name: string) =>
    request<{ token: string; metadata: EndpointTokenMeta }>(`/tenants/${tenant}/endpoints/${slug}/tokens`, {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  revokeToken: (tenant: string, slug: string, tokenId: string) =>
    request<void>(`/tenants/${tenant}/endpoints/${slug}/tokens/${tokenId}`, {
      method: "DELETE",
    }),

  publish: (tenant: string, baseRevision: string, message?: string) =>
    request<DeploymentItem>(`/tenants/${tenant}/publish`, {
      method: "POST",
      body: JSON.stringify({ baseRevision, message: message ?? "" }),
    }),
  rollback: (tenant: string, version: number) =>
    request<DeploymentItem>(`/tenants/${tenant}/rollback`, {
      method: "POST",
      body: JSON.stringify({ version }),
    }),
  listDeployments: (tenant: string) =>
    request<{ items: DeploymentItem[] }>(`/tenants/${tenant}/deployments`).then((r) => r.items),
  listAuditLogs: (tenant: string) =>
    request<{ items: AuditLogItem[] }>(`/tenants/${tenant}/audit-logs`).then((r) => r.items),
};
