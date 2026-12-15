import { msg } from "./i18n.ts";
import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import type {
  AppItem,
  DeploymentItem,
  EndpointItem,
  PrebuiltToolBinding,
  SourceItem,
  ToolItem,
} from "@toolbox-studio/shared";
import { AppWindow, Database, SquareTerminal, Waypoints } from "lucide-react";
import { toast } from "sonner";
import { api } from "./api";

export const kinds = ["connections", "tools", "apps", "endpoints"] as const;
export type Kind = typeof kinds[number];
export const meta = {
  connections: {
    get create() { return msg("新建数据源"); },
    icon: Database,
    get name() { return msg("数据源"); },
    get field() { return msg("连接类型"); },
    get relation() { return msg("关联工具"); },
    get empty() { return msg("连接数据库或 HTTP 服务，为自定义工具提供数据。"); },
  },
  tools: {
    get create() { return msg("新建自定义工具"); },
    icon: SquareTerminal,
    get name() { return msg("自定义工具"); },
    get field() { return msg("数据源"); },
    get relation() { return msg("使用端点"); },
    get empty() { return msg("选择已连接的数据源，配置查询、命令或 HTTP 请求，调试后绑定端点。"); },
  },
  apps: {
    get create() { return msg("新建 MCP App"); },
    icon: AppWindow, name: "MCP App",
    get field() { return msg("资源类型"); },
    get relation() { return msg("绑定工具"); },
    get empty() { return msg("使用 HTML、模板或远程资源，为工具结果添加交互界面。"); },
  },
  endpoints: {
    get create() { return msg("新建 MCP 端点"); },
    icon: Waypoints,
    get name() { return msg("MCP 端点"); },
    get field() { return msg("鉴权"); },
    get relation() { return msg("授权工具"); },
    get empty() { return msg("把工具组合成可独立接入的 MCP 服务。"); },
  },
};
export interface Config {
  connections: SourceItem[];
  tools: ToolItem[];
  apps: AppItem[];
  endpoints: EndpointItem[];
}
export type RecordItem = Config[Kind][number];
export const keyOf = (item: RecordItem) => "toolNamesJson" in item ? item.slug : item.name;
export const urlFor = (tenant: string, slug: string) => location.origin + "/mcp/" + tenant + "/" + slug;

export async function copyText(value: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.success(msg("已复制到剪贴板"));
  } catch {
    toast.error(msg("无法访问剪贴板，请手动复制"));
  }
}

export function names(raw: string): string[] {
  try {
    const values = JSON.parse(raw);
    return Array.isArray(values) ? values.filter(v => typeof v === "string") : [];
  } catch { return []; }
}

export function prebuiltBindings(raw?: string): PrebuiltToolBinding[] {
  if (!raw) return [];
  try {
    const values = JSON.parse(raw);
    return Array.isArray(values)
      ? values.filter(
          (v): v is PrebuiltToolBinding =>
            typeof v === "object" &&
            v !== null &&
            typeof v.sourceName === "string" &&
            typeof v.toolName === "string"
        )
      : [];
  } catch {
    return [];
  }
}

export function linked(config: Config, kind: Kind, name: string) {
  switch (kind) {
    case "connections": return config.tools.filter(t => t.sourceName === name);
    case "apps": return config.tools.filter(t => t.uiResourceName === name);
    case "tools": return config.endpoints.filter(e => names(e.toolNamesJson).includes(name));
    case "endpoints": {
      const ep = config.endpoints.find(e => e.slug === name);
      const bound = names(ep?.toolNamesJson ?? "[]");
      return config.tools.filter(t => bound.includes(t.name));
    }
  }
}

type Change = { kind: Kind; name: string; action: "新增" | "修改" | "移除" };

// Compare immutable row IDs and update timestamps, never display raw credentials or snapshot payloads.
function compare(config: Config, release?: DeploymentItem) {
  const changes: Change[] = [];
  const liveEndpoints = new Set<string>();
  try {
    const snapshot = release ? JSON.parse(release.snapshotJson) : {};
    for (const kind of kinds) {
      const rows = snapshot[kind === "connections" ? "sources" : kind] ?? [];
      if (!Array.isArray(rows)) return null;
      const previous = new Map<string, RecordItem>(rows.map(item => [keyOf(item), item]));
      if (kind === "endpoints") for (const item of rows) {
        if (item.enabled) liveEndpoints.add(item.slug);
      }
      for (const item of config[kind]) {
        const name = keyOf(item);
        const old = previous.get(name);
        if (!old) changes.push({ kind, name, action: "新增" });
        else if (old.id !== item.id || old.updatedAt !== item.updatedAt) changes.push({ kind, name, action: "修改" });
        previous.delete(name);
      }
      previous.forEach((_, name) => changes.push({ kind, name, action: "移除" }));
    }
    return { changes, liveEndpoints };
  } catch { return null; }
}

export function useWorkspace(tenant: string, enabled: boolean) {
  const options = { enabled, staleTime: 15_000 };
  const sources = useQuery({ ...options, queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });
  const tools = useQuery({ ...options, queryKey: ["tools", tenant], queryFn: () => api.listTools(tenant) });
  const apps = useQuery({ ...options, queryKey: ["apps", tenant], queryFn: () => api.listApps(tenant) });
  const endpoints = useQuery({ ...options, queryKey: ["endpoints", tenant], queryFn: () => api.listEndpoints(tenant) });
  const versions = useQuery({ ...options, queryKey: ["deployments", tenant], queryFn: () => api.listDeployments(tenant) });
  const queries = [sources, tools, apps, endpoints, versions];
  const loading = queries.some(q => q.isPending);
  const error = queries.find(q => q.isError)?.error;
  const live = versions.data?.find(d => d.status === "published");
  const config = useMemo(() => ({
    connections: sources.data ?? [], tools: tools.data ?? [], apps: apps.data ?? [], endpoints: endpoints.data ?? [],
  }), [sources.data, tools.data, apps.data, endpoints.data]);
  const diff = useMemo(() => loading || error ? null : compare(config, live), [config, live, loading, error]);
  return { tenant, config, live, diff, loading, error, fetching: queries.some(q => q.isFetching),
    refresh: () => Promise.all(queries.map(q => q.refetch())) };
}

export type Workspace = ReturnType<typeof useWorkspace>;
export type Navigate = (page: string, id?: string) => void;
