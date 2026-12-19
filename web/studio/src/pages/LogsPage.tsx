import { msg, locale } from "@/lib/i18n";
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { Bar, BarChart, CartesianGrid, Cell, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Filter, matches } from "@/components/Filter";
import { Choice } from "@/components/Choice";
import { Facet, pageOf, Pagination, SortHead, useListView } from "@/components/ListControls";
import { AuditDetail } from "@/components/AuditDetail";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";

export function LogsPage({ tenant }: { tenant: string }) {
  const list = useListView(tenant + "/logs");
  const { view, update } = list;
  const logs = useQuery({ queryKey: ["logs", tenant], queryFn: () => api.listAuditLogs(tenant) });
  const rows = logs.data ?? [];
  const [detail, setDetail] = useState<typeof rows[number]>();
  const since = Date.now() - Number(view.hours) * 3600000;
  const filtered = rows.filter(l => matches(view.query, l.action, l.endpointSlug, l.targetId, l.actor) &&
    (!view.status || l.status !== "ok") && (!view.field || l.endpointSlug === view.field) &&
    (!view.hours || Date.parse(l.createdAt) >= since));
  filtered.sort((a, b) => (view.descending ? -1 : 1) * (view.sort === "duration" ? a.durationMs - b.durationMs : Date.parse(a.createdAt) - Date.parse(b.createdAt)));

  const toolStats = useMemo(() => {
    const map = new Map<string, { name: string; calls: number; totalMs: number }>();
    for (const row of rows) {
      const key = row.targetId || row.action;
      const entry = map.get(key) ?? { name: key, calls: 0, totalMs: 0 };
      entry.calls += 1;
      entry.totalMs += row.durationMs;
      map.set(key, entry);
    }
    return [...map.values()]
      .sort((a, b) => b.calls - a.calls)
      .slice(0, 8)
      .map(item => ({
        name: item.name.length > 18 ? item.name.slice(0, 16) + "…" : item.name,
        calls: item.calls,
        avgMs: Math.round(item.totalMs / item.calls),
      }));
  }, [rows]);

  return <section className="directory">
    <div className="page-heading">
      <div><h1>{msg("调用日志与审计")}<small aria-live="polite">{filtered.length}</small></h1><p className="text-xs text-muted-foreground">{msg("最近 100 条记录内筛选 · 点击动作查看详情")}</p></div>
      <Button variant="outline" disabled={logs.isFetching} onClick={() => logs.refetch()}><RefreshCw className={logs.isFetching ? "animate-spin" : ""} />{msg("刷新")}</Button>
    </div>
    {toolStats.length > 0 && (
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card className="gap-2 p-4">
          <div>
            <h2 className="text-sm font-semibold">{msg("高频调用分布")}</h2>
            <p className="text-xs text-muted-foreground">{msg("识别高频工具与核心操作负载")}</p>
          </div>
          <div className="h-[clamp(12rem,22dvh,26rem)] w-full text-xs">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={toolStats} margin={{ top: 8, right: 12, left: -18, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis dataKey="name" tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} />
                <YAxis allowDecimals={false} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} />
                <Tooltip contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12, color: "var(--foreground)" }} />
                <Bar dataKey="calls" name={msg("调用次数")} fill="var(--primary)" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </Card>
        <Card className="gap-2 p-4">
          <div>
            <h2 className="text-sm font-semibold">{msg("平均耗时对比 (ms)")}</h2>
            <p className="text-xs text-muted-foreground">{msg("基于审计耗时聚合统计")}</p>
          </div>
          <div className="h-[clamp(12rem,22dvh,26rem)] w-full text-xs">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={toolStats} margin={{ top: 8, right: 12, left: -18, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis dataKey="name" tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} />
                <YAxis allowDecimals={false} tick={{ fontSize: 10, fill: "var(--muted-foreground)" }} tickLine={false} axisLine={false} />
                <Tooltip contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 8, fontSize: 12, color: "var(--foreground)" }} />
                <Bar dataKey="avgMs" name={msg("平均耗时 (ms)")} radius={[4, 4, 0, 0]}>
                  {toolStats.map((entry, idx) => (
                    <Cell key={idx} fill={entry.avgMs > 100 ? "#f59e0b" : "#10b981"} />
                  ))}
                </Bar>
              </BarChart>
            </ResponsiveContainer>
          </div>
        </Card>
      </div>
    )}
    <div className="directory-tools">
      <Filter value={view.query} change={query => update({ query })} label={msg("搜索动作、端点、目标或调用方")} empty={false} />
      <Facet label={msg("端点")} value={view.field} values={rows.map(l => l.endpointSlug)} change={field => update({ field })} />
      <Choice className="list-facet" label={msg("时间范围")} value={view.hours} onChange={hours => update({ hours })}
        options={[{ value: "", label: msg("全部时间") }, { value: "1", label: msg("近 1 小时") }, { value: "24", label: msg("近 24 小时") }, { value: "168", label: msg("近 7 天") }]} />
      <Button variant={view.status ? "secondary" : "outline"} aria-pressed={!!view.status} onClick={() => update({ status: view.status ? "" : "failed" })}>{msg("仅看失败")}</Button>
      {list.active && <Button variant="ghost" onClick={list.reset}>{msg("重置")}</Button>}
    </div>
    {logs.isError && <p role="alert" className="text-sm text-destructive">{msg("加载失败，请刷新重试。")}</p>}
    <div ref={list.frame} className="sheet-list list-frame">
      <Table aria-label={msg("审计记录")} className="audit-table">
        <TableHeader><TableRow>
          <SortHead list={list} column="time" label={msg("时间")} /><TableHead>{msg("动作")}</TableHead><TableHead>{msg("端点")}</TableHead>
          <TableHead>{msg("目标对象")}</TableHead><TableHead>{msg("调用方")}</TableHead><TableHead>{msg("状态")}</TableHead><SortHead list={list} column="duration" label={msg("耗时")} />
        </TableRow></TableHeader>
        <TableBody>
          {pageOf(filtered, view).map(l => <TableRow key={l.id}>
            <TableCell className="tabular-nums">{new Date(l.createdAt).toLocaleString(locale)}</TableCell>
            <TableCell><Button variant="link" size="fit" onClick={() => setDetail(l)}>{l.action}</Button></TableCell>
            <TableCell title={l.endpointSlug}>{l.endpointSlug || "—"}</TableCell>
            <TableCell title={l.targetId}>{l.targetId || "—"}</TableCell><TableCell title={l.actor}>{l.actor || "—"}</TableCell>
            <TableCell><span className={l.status === "ok" ? "state" : "state failed"}>{l.status === "ok" ? msg("成功") : msg("失败")}</span></TableCell>
            <TableCell className="tabular-nums">{l.durationMs} ms</TableCell>
          </TableRow>)}
        </TableBody>
      </Table>
      {!filtered.length && !logs.isError && <div className="empty">{logs.isPending ? msg("正在读取记录…") : list.active ? msg("没有匹配的记录") : msg("暂无审计记录")}</div>}
      <Pagination list={list} total={filtered.length} />
    </div>
    <AuditDetail detail={detail} close={() => setDetail(undefined)} />
  </section>;
}
