import type {
  AppItem,
  AuditLogItem,
  CatalogResponse,
  DeploymentItem,
  EndpointItem,
  EndpointTokenMeta,
  PrebuiltToolBinding,
  PrebuiltToolDescriptor,
  SchemaResponse,
  SourceItem,
  SourcePolicy,
  Tenant,
  ToolItem,
  TypeDescriptor,
} from "@toolbox-studio/shared";

export interface AdminUser {
  id: string;
  username: string;
  role: string;
  enabled: boolean;
  mustChangePassword?: boolean;
  lastLoginAt?: string;
  createdAt?: string;
}

export interface AuthSessionItem {
  id: string;
  createdAt: string;
  lastSeenAt: string;
  expiresAt: string;
  current: boolean;
}

export interface WorkspaceAPIKeyItem {
  id: string;
  workspaceId: string;
  name: string;
  tokenPrefix: string;
  scopes: string[];
  expiresAt?: string;
  lastUsedAt?: string;
  revokedAt?: string;
  createdAt: string;
}

function readCookie(name: string): string {
  if (typeof document === "undefined") return "";
  const match = document.cookie.split("; ").find((row) => row.startsWith(`${name}=`));
  return match ? decodeURIComponent(match.slice(name.length + 1)) : "";
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  const method = (init?.method ?? "GET").toUpperCase();
  if (!headers.has("Content-Type") && init?.body && !(init.body instanceof FormData)) {
    headers.set("Content-Type", "application/json");
  }
  if (!["GET", "HEAD", "OPTIONS"].includes(method)) {
    const csrf = readCookie("studio_csrf");
    if (csrf) headers.set("X-CSRF-Token", csrf);
  }
  const resp = await fetch(`/api/v1${path}`, { ...init, headers, credentials: "same-origin" });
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
        : typeof data === "string" && data.trim()
          ? data.trim()
          : `HTTP ${resp.status}`;
    const err = new Error(errMsg) as Error & { status?: number };
    err.status = resp.status;
    if (resp.status === 401 && path !== "/auth/login" && typeof window !== "undefined") {
      window.dispatchEvent(new Event("studio:unauthorized"));
    }
    throw err;
  }
  return data as T;
}

async function requestText(path: string): Promise<string> {
  const headers = new Headers();
  const resp = await fetch(`/api/v1${path}`, { headers, credentials: "same-origin" });
  const text = await resp.text();
  if (!resp.ok) {
    throw new Error(text || `HTTP ${resp.status}`);
  }
  return text;
}

export const api = {
  login: (username: string, password: string) =>
    request<{ user: AdminUser; csrfToken: string }>("/auth/login", {
      method: "POST",
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<void>("/auth/logout", { method: "POST" }),
  me: () => request<{ user: AdminUser; csrfToken?: string; legacy?: boolean }>("/auth/me"),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<void>("/auth/change-password", {
      method: "POST",
      body: JSON.stringify({ currentPassword, newPassword }),
    }),
  sessions: () => request<{ items: AuthSessionItem[] }>("/auth/sessions").then((r) => r.items),
  revokeSession: (id: string) => request<void>(`/auth/sessions/${encodeURIComponent(id)}`, { method: "DELETE" }),

  listWorkspaces: () => request<{ items: Tenant[] }>("/workspaces").then((r) => r.items),
  createWorkspace: (body: { slug: string; name: string; description?: string }) =>
    request<Tenant>("/workspaces", { method: "POST", body: JSON.stringify(body) }),
  updateWorkspace: (workspace: string, body: { name?: string; description?: string }) =>
    request<Tenant>(`/workspaces/${encodeURIComponent(workspace)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  disableWorkspace: (workspace: string) =>
    request<Tenant>(`/workspaces/${encodeURIComponent(workspace)}/disable`, { method: "POST" }),
  enableWorkspace: (workspace: string) =>
    request<Tenant>(`/workspaces/${encodeURIComponent(workspace)}/enable`, { method: "POST" }),

  listWorkspaceAPIKeys: (workspace: string) =>
    request<{ items: WorkspaceAPIKeyItem[] }>(`/workspaces/${encodeURIComponent(workspace)}/api-keys`).then((r) => r.items),
  createWorkspaceAPIKey: (
    workspace: string,
    body: { name: string; scopes?: string[]; expiresAt?: string },
  ) =>
    request<{ key: WorkspaceAPIKeyItem; token: string }>(`/workspaces/${encodeURIComponent(workspace)}/api-keys`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  revokeWorkspaceAPIKey: (workspace: string, id: string) =>
    request<void>(`/workspaces/${encodeURIComponent(workspace)}/api-keys/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),

  draft: (workspace: string) => request<{ revision: string; yaml: string }>(`/workspaces/${workspace}/draft`),
  unpackDraft: (workspace: string, body: FormData) =>
    request<{ yaml: string }>(`/workspaces/${workspace}/draft/unpack`, { method: "POST", body }),
  editDraft: (workspace: string, body: FormData, preview: boolean) =>
    request<{ revision: string; changes: { action: string; kind: string; name: string }[] }>(
      `/workspaces/${workspace}/draft?preview=${preview}`,
      { method: "POST", body },
    ),
  agents: (workspace: string) =>
    request<{ id: string; name: string; testSource: string; createdAt?: string }[]>(`/workspaces/${workspace}/agents`),
  issueAgent: (workspace: string, name: string, testSource: string) =>
    request<{ token: string }>(`/workspaces/${workspace}/agents`, {
      method: "POST",
      body: JSON.stringify({ name, testSource }),
    }),
  revokeAgent: (workspace: string, id: string) =>
    request<void>(`/workspaces/${workspace}/agents/${id}`, { method: "DELETE" }),
  getAIDevelopmentSkill: () => requestText("/skills/ai-development"),
  getManagementStatus: () =>
    request<{ enabled: boolean; tenant: string; tenantExists: boolean; url: string }>("/meta/management-mcp"),

  getSchemas: () =>
    request<{
      sources: TypeDescriptor[];
      tools: TypeDescriptor[];
      prebuiltTools?: Record<string, PrebuiltToolDescriptor[]>;
    }>("/meta/schemas"),
  installDriver: (id: string) => request<import("@toolbox-studio/shared").CatalogProduct>(
    "/drivers/" + encodeURIComponent(id) + "/install", { method: "POST" },
  ),
  getCatalog: (params?: { q?: string; category?: string; capability?: string }) => {
    const search = new URLSearchParams();
    if (params?.q) search.set("q", params.q);
    if (params?.category) search.set("category", params.category);
    if (params?.capability) search.set("capability", params.capability);
    const query = search.toString();
    return request<CatalogResponse>(`/catalog${query ? `?${query}` : ""}`);
  },

  listSources: (workspace: string) =>
    request<{ items: SourceItem[] }>(`/workspaces/${workspace}/sources`).then((r) => r.items),
  testSource: (workspace: string, body: { name: string; type: string; config: Record<string, unknown> }) =>
    request<{ ok: boolean; latencyMs?: number; error?: string }>(`/workspaces/${workspace}/sources/test`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  testStoredSource: (workspace: string, name: string) =>
    request<{ ok: boolean; latencyMs?: number; error?: string }>(
      `/workspaces/${workspace}/sources/${encodeURIComponent(name)}/test`,
      { method: "POST" },
    ),
  upsertSource: (
    workspace: string,
    version: string,
    body: {
      name: string;
      type: string;
      productId?: string;
      config: Record<string, unknown>;
      policy?: SourcePolicy;
      enabled?: boolean;
      migrateLegacyJdbc?: boolean;
    },
  ) =>
    request<SourceItem>(`/workspaces/${workspace}/sources`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  deleteSource: (workspace: string, name: string) =>
    request<void>(`/workspaces/${workspace}/sources/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),
  getSourceSchema: (workspace: string, name: string) =>
    request<SchemaResponse>(`/workspaces/${workspace}/sources/${encodeURIComponent(name)}/schema`),

  listTools: (workspace: string) => request<{ items: ToolItem[] }>(`/workspaces/${workspace}/tools`).then((r) => r.items),
  upsertTool: (
    workspace: string,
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
    request<ToolItem>(`/workspaces/${workspace}/tools`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  debugTool: (
    workspace: string,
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
      `/workspaces/${workspace}/tools/debug`,
      { method: "POST", body: JSON.stringify(body) },
    ),
  deleteTool: (workspace: string, name: string) =>
    request<void>(`/workspaces/${workspace}/tools/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),

  listApps: (workspace: string) => request<{ items: AppItem[] }>(`/workspaces/${workspace}/apps`).then((r) => r.items),
  deleteApp: (workspace: string, name: string) =>
    request<void>(`/workspaces/${workspace}/apps/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),

  listEndpoints: (workspace: string) =>
    request<{ items: EndpointItem[] }>(`/workspaces/${workspace}/endpoints`).then((r) => r.items),
  upsertEndpoint: (
    workspace: string,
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
    request<EndpointItem>(`/workspaces/${workspace}/endpoints`, {
      method: "POST",
      headers: { "X-Studio-Version": version },
      body: JSON.stringify(body),
    }),
  deleteEndpoint: (workspace: string, slug: string) =>
    request<void>(`/workspaces/${workspace}/endpoints/${encodeURIComponent(slug)}`, {
      method: "DELETE",
    }),
  playgroundCall: (workspace: string, slug: string, rpcPayload: Record<string, unknown>) =>
    request<Record<string, unknown>>(`/workspaces/${workspace}/endpoints/${slug}/playground`, {
      method: "POST",
      body: JSON.stringify(rpcPayload),
    }),

  listTokens: (workspace: string, slug: string) =>
    request<{ items: EndpointTokenMeta[] }>(`/workspaces/${workspace}/endpoints/${slug}/tokens`).then((r) => r.items),
  createToken: (workspace: string, slug: string, name: string) =>
    request<{ token: string; metadata: EndpointTokenMeta }>(`/workspaces/${workspace}/endpoints/${slug}/tokens`, {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  revokeToken: (workspace: string, slug: string, tokenId: string) =>
    request<void>(`/workspaces/${workspace}/endpoints/${slug}/tokens/${tokenId}`, {
      method: "DELETE",
    }),

  publish: (workspace: string, baseRevision: string, message?: string) =>
    request<DeploymentItem>(`/workspaces/${workspace}/publish`, {
      method: "POST",
      body: JSON.stringify({ baseRevision, message: message ?? "" }),
    }),
  rollback: (workspace: string, version: number) =>
    request<DeploymentItem>(`/workspaces/${workspace}/rollback`, {
      method: "POST",
      body: JSON.stringify({ version }),
    }),
  listDeployments: (workspace: string) =>
    request<{ items: DeploymentItem[] }>(`/workspaces/${workspace}/deployments`).then((r) => r.items),
  listAuditLogs: (workspace: string) =>
    request<{ items: AuditLogItem[] }>(`/workspaces/${workspace}/audit-logs`).then((r) => r.items),
};
