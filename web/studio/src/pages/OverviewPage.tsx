import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ArrowRight,
  Copy,
  Database,
  Plus,
  Radio,
  Wrench,
  Zap,
} from "lucide-react";
import { CartesianGrid, Legend, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { msg, locale } from "@/lib/i18n";
import { copyText, names, prebuiltBindings, urlFor, type Navigate, type Workspace } from "@/lib/workspace";

const CALL_ACTION = "mcp.tools/call";

function callCountFor(logs: { action: string; endpointSlug: string; createdAt: string }[], slug: string, since: number) {
  return logs.filter(l => l.action === CALL_ACTION && l.endpointSlug === slug && Date.parse(l.createdAt) >= since).length;
}

export function OverviewPage({ tenant, space, go }: { tenant: string; space: Workspace; go: Navigate }) {
  const logs = useQuery({ queryKey: ["logs", tenant], queryFn: () => api.listAuditLogs(tenant) });
  const deployments = useQuery({ queryKey: ["deployments", tenant], queryFn: () => api.listDeployments(tenant) });
  const { connections, tools, endpoints } = space.config;
  const rows = logs.data ?? [];
  const now = useMemo(() => Date.now(), [rows.length]);
  const since24h = now - 24 * 3600 * 1000;
  const recentCalls = rows.filter(l => l.action === CALL_ACTION && Date.parse(l.createdAt) >= since24h);
  const okCalls = recentCalls.filter(l => l.status === "ok");
  const avgLatency = recentCalls.length
    ? Math.round(recentCalls.reduce((sum, l) => sum + l.durationMs, 0) / recentCalls.length)
    : 0;
  const successRate = recentCalls.length ? Math.round((okCalls.length / recentCalls.length) * 1000) / 10 : 100;
  const healthySources = connections.filter(s => s.enabled && !s.needsConfiguration).length;
  const incompleteSources = connections.filter(s => s.enabled && s.needsConfiguration).length;
  const liveEndpoints = space.diff?.liveEndpoints ?? new Set<string>();
  const liveCount = endpoints.filter(e => e.enabled && liveEndpoints.has(e.slug)).length;
  const pendingChanges = space.diff?.changes.length ?? 0;
  const live = space.live;

  const seriesSlugs = useMemo(() => {
    const configured = endpoints.map(e => e.slug);
    const active = [...new Set(rows.filter(l => l.action === CALL_ACTION && l.endpointSlug).map(l => l.endpointSlug))];
    return [...configured, ...active.filter(slug => !configured.includes(slug))].slice(0, 2);
  }, [endpoints, rows]);

  const trend = useMemo(() => {
    const bucketMs = 3600 * 1000;
    const end = new Date(now);
    end.setMinutes(0, 0, 0);
    const starts = Array.from({ length: 24 }, (_, i) => end.getTime() - (23 - i) * bucketMs);
    return starts.map(start => {
      const point: Record<string, string | number> = {
        time: new Date(start).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" }),
      };
      for (const slug of seriesSlugs) point[slug] = 0;
      for (const entry of rows) {
        if (entry.action !== CALL_ACTION) continue;
        const at = Date.parse(entry.createdAt);
        if (at < start || at >= start + bucketMs) continue;
        if (!seriesSlugs.includes(entry.endpointSlug)) continue;
        point[entry.endpointSlug] = Number(point[entry.endpointSlug] ?? 0) + 1;
      }
      return point;
    });
  }, [rows, seriesSlugs, now]);

  const colors = ["var(--primary)", "#10b981"];
  const recentDeployments = (deployments.data ?? []).slice(0, 4);

  return (
    <div className="space-y-5">
      {/* Welcome / status banner */}
      <div className="flex flex-col justify-between gap-4 rounded-xl border bg-card p-5 sm:flex-row sm:items-center">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">
              <span className="size-1.5 rounded-full bg-emerald-500" />
              {space.error ? msg("同步异常") : msg("Control Plane 运行正常")}
            </span>
            <span className="text-xs text-muted-foreground">
              {live ? msg("工作区版本 v{0}", live.version) : msg("尚未发布版本")}
              {pendingChanges > 0 ? ` · ${msg("{0} 项待发布变更", pendingChanges)}` : ""}
            </span>
          </div>
          <h1 className="mt-2 text-lg font-semibold tracking-tight">{msg("Database MCP Studio 可视化控制面")}</h1>
          <p className="mt-0.5 text-xs leading-5 text-muted-foreground">
            {msg("统一编排数据源、参数化 SQL 工具元数据与 MCP App 资源，支持零停机热发布标准 MCP 端点。")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => go("tools", "new")}>
            <Plus className="size-3.5" />
            {msg("新建工具")}
          </Button>
          <Button size="sm" onClick={() => go("endpoints")}>
            <Radio className="size-3.5" />
            {msg("管理 MCP 端点")}
          </Button>
        </div>
      </div>

      {/* KPI cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="gap-2 p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>{msg("24h MCP 工具调用")}</span>
            <Zap className="size-4 text-primary" />
          </div>
          <div className="text-2xl font-bold tracking-tight tabular-nums">{recentCalls.length.toLocaleString(locale)}</div>
          <div className="text-2xs text-muted-foreground">
            {msg("平均耗时 {0}ms · 成功率 {1}%", avgLatency, successRate)}
          </div>
        </Card>
        <Card className="gap-2 p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>{msg("已发布 MCP 端点")}</span>
            <Radio className="size-4 text-emerald-500" />
          </div>
          <div className="flex items-baseline gap-2">
            <span className="text-2xl font-bold tracking-tight tabular-nums">{liveCount}</span>
            <span className="text-xs text-muted-foreground">{msg("/ {0} 个端点", endpoints.length)}</span>
          </div>
          <div className="text-2xs text-muted-foreground">{msg("支持 Streamable HTTP 与 SSE 协议")}</div>
        </Card>
        <Card className="gap-2 p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>{msg("纳管 Tools 元数据")}</span>
            <Wrench className="size-4 text-blue-500" />
          </div>
          <div className="flex items-baseline gap-2">
            <span className="text-2xl font-bold tracking-tight tabular-nums">{tools.length}</span>
            <span className="text-xs font-medium text-primary">{msg("{0} 个数据源", connections.length)}</span>
          </div>
          <div className="text-2xs text-muted-foreground">
            {msg("覆盖 {0} 个 MCP-App 资源 · 均已校验配置", space.config.apps.length)}
          </div>
        </Card>
        <Card className="gap-2 p-4">
          <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
            <span>{msg("数据源连接池健康")}</span>
            <Database className="size-4 text-amber-500" />
          </div>
          <div className="flex items-baseline gap-2">
            <span className="text-2xl font-bold tracking-tight tabular-nums">{healthySources}/{connections.length}</span>
            <span className={"text-xs font-medium " + (incompleteSources ? "text-amber-600 dark:text-amber-400" : "text-emerald-600 dark:text-emerald-400")}>
              {incompleteSources ? msg("{0} 个待补全", incompleteSources) : msg("全部健康")}
            </span>
          </div>
          <div className="text-2xs text-muted-foreground">
            {msg("已启用 {0} / {1}", connections.filter(s => s.enabled).length, connections.length)}
          </div>
        </Card>
      </div>

      {/* Trend + recent releases */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <Card className="gap-3 p-5 lg:col-span-2">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold">
                MCP <code className="font-mono text-primary">tools/call</code> {msg("调用量趋势 (近 24 小时)")}
              </h2>
              <p className="text-xs text-muted-foreground">{msg("按端点统计最近 24 小时调用量")}</p>
            </div>
            <Badge variant="secondary" className="text-2xs font-normal">{msg("审计日志")}</Badge>
          </div>
          {recentCalls.length > 0 ? (
            <div className="h-64 w-full text-xs">
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={trend} margin={{ top: 8, right: 12, left: -18, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                  <XAxis dataKey="time" tick={{ fontSize: 11, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} minTickGap={28} />
                  <YAxis allowDecimals={false} tick={{ fontSize: 11, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} />
                  <Tooltip
                    contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12, color: "var(--foreground)" }}
                  />
                  {seriesSlugs.length > 1 && <Legend wrapperStyle={{ fontSize: 11 }} />}
                  {seriesSlugs.map((slug, index) => (
                    <Line
                      key={slug}
                      type="monotone"
                      dataKey={slug}
                      name={slug}
                      stroke={colors[index % colors.length]}
                      strokeWidth={2}
                      dot={{ r: 2 }}
                      activeDot={{ r: 4 }}
                    />
                  ))}
                </LineChart>
              </ResponsiveContainer>
            </div>
          ) : (
            <div className="flex h-64 flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-xs text-muted-foreground">
              <Activity className="size-5 opacity-60" />
              {logs.isPending ? msg("正在读取调用记录…") : msg("近 24 小时暂无调用记录，发布端点并调用后这里会展示趋势。")}
            </div>
          )}
        </Card>

        <Card className="gap-3 p-5">
          <div className="flex items-start justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold">{msg("最近发布记录")}</h2>
              <p className="text-xs text-muted-foreground">{msg("工作区发布历史")}</p>
            </div>
            <Button variant="link" size="fit" className="h-auto p-0 text-xs" onClick={() => go("deployments")}>
              {msg("查看全部")}
            </Button>
          </div>
          <div className="divide-y rounded-lg border">
            {recentDeployments.length === 0 ? (
              <p className="p-4 text-center text-xs text-muted-foreground">
                {deployments.isPending ? msg("加载中…") : msg("暂无发布记录")}
              </p>
            ) : recentDeployments.map(dep => {
              const current = dep.status === "published" && dep.id === live?.id;
              const failed = dep.status === "failed";
              return (
                <div key={dep.id} className="space-y-1.5 px-3.5 py-3 transition-colors hover:bg-muted/30">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span
                        className={
                          "size-1.5 shrink-0 rounded-full " +
                          (current ? "bg-emerald-500" : failed ? "bg-destructive" : "bg-muted-foreground/50")
                        }
                      />
                      <span className="text-xs font-medium text-foreground">v{dep.version}</span>
                      <span
                        className={
                          "inline-flex items-center rounded-full px-2 py-0.5 text-2xs font-medium " +
                          (current
                            ? "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                            : failed
                              ? "bg-destructive/10 text-destructive"
                              : "bg-muted text-muted-foreground")
                        }
                      >
                        {current ? msg("当前运行") : failed ? msg("失败") : msg("历史版本")}
                      </span>
                    </div>
                    <span className="shrink-0 text-2xs tabular-nums text-muted-foreground">
                      {new Date(dep.createdAt).toLocaleString(locale, { dateStyle: "short", timeStyle: "short" })}
                    </span>
                  </div>
                  <p className="truncate text-xs text-muted-foreground" title={dep.message || undefined}>
                    {dep.message || msg("已发布工作区配置")}
                  </p>
                </div>
              );
            })}
          </div>
        </Card>
      </div>

      {/* Active endpoints table */}
      <Card className="gap-0 overflow-hidden p-0">
        <div className="flex items-center justify-between gap-2 border-b px-5 py-3.5">
          <h2 className="text-sm font-semibold">{msg("在线 MCP 端点一览")}</h2>
          <Button variant="link" size="fit" className="h-auto p-0 text-xs" onClick={() => go("endpoints")}>
            {msg("配置与发布 →")}
          </Button>
        </div>
        <div className="overflow-x-auto">
          <Table className="catalog-table overview-endpoints-table">
            <TableHeader>
              <TableRow>
                <TableHead>{msg("端点")}</TableHead>
                <TableHead>{msg("传输协议")}</TableHead>
                <TableHead>{msg("包含工具")}</TableHead>
                <TableHead>{msg("24h 调用")}</TableHead>
                <TableHead>{msg("状态")}</TableHead>
                <TableHead className="text-right">{msg("操作")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {endpoints.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="py-8 text-center text-xs text-muted-foreground">
                    {msg("暂无端点")}，<Button variant="link" size="fit" className="h-auto p-0 text-xs" onClick={() => go("endpoints", "new")}>{msg("去创建")}</Button>
                  </TableCell>
                </TableRow>
              ) : endpoints.map(ep => {
                const liveEp = ep.enabled && liveEndpoints.has(ep.slug);
                const toolCount = names(ep.toolNamesJson).length + prebuiltBindings(ep.prebuiltToolsJson).length;
                const callCount = callCountFor(rows, ep.slug, since24h);
                return (
                  <TableRow key={ep.id} className="cursor-pointer" onClick={() => go("endpoints", ep.id)}>
                    <TableCell>
                      <div className="truncate text-sm font-medium text-foreground">{ep.name || ep.slug}</div>
                      <div className="mt-0.5 truncate text-xs text-muted-foreground">/mcp/{tenant}/{ep.slug}</div>
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">Streamable HTTP</TableCell>
                    <TableCell>
                      <Badge variant="secondary" className="font-medium">{toolCount} Tools</Badge>
                    </TableCell>
                    <TableCell className="text-xs tabular-nums">{callCount.toLocaleString(locale)}</TableCell>
                    <TableCell>
                      <span className="inline-flex items-center gap-1.5 text-xs">
                        <span className={"size-1.5 rounded-full " + (liveEp ? "bg-emerald-500" : "bg-amber-500")} />
                        {liveEp ? msg("已上线") : msg("未上线")}
                      </span>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="entry-actions justify-end">
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-7 text-2xs"
                          onClick={(e) => { e.stopPropagation(); copyText(urlFor(tenant, ep.slug)); }}
                        >
                          <Copy className="size-3" />
                          {msg("复制 URL")}
                        </Button>
                        {liveEp && (
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-7 text-2xs"
                            onClick={(e) => { e.stopPropagation(); go("playground", ep.slug); }}
                          >
                            <ArrowRight className="size-3" />
                            {msg("调试")}
                          </Button>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      </Card>
    </div>
  );
}
