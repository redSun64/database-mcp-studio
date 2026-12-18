import { msg, locale } from "@/lib/i18n";
import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Ellipsis, Copy, Files, Play, Plus, Pencil, Trash2, ChevronDown, Wrench, Waypoints, Activity, FileCode2 } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Filter, matches } from "@/components/Filter";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Table, TableHeader, TableRow, TableBody, TableHead, TableCell } from "@/components/ui/table";
import { Facet, pageOf, Pagination, SortHead, useListView } from "@/components/ListControls";
import { SourceIcon } from "@/components/SourcePicker";
import { api } from "@/lib/api";
import { copyText, keyOf, linked, meta, names, prebuiltBindings, urlFor, type Kind, type Navigate, type RecordItem, type Workspace } from "@/lib/workspace";

function appTypeLabel(type: string) {
  if (type === "remote") return msg("远程资源");
  if (type === "file" || type === "html") return "HTML";
  return type || "—";
}

function fields(item: RecordItem) {
  if ("toolNamesJson" in item) return [item.name, item.authMode === "token" ? "Bearer Token" : msg("公开访问")];
  if ("sourceName" in item) return [item.description, item.sourceName];
  if ("uri" in item) {
    const options = JSON.parse(item.configJson || "{}");
    return [options.description || item.uri || `ui://${item.name}`, item.type];
  }
  return ["", item.type];
}

export function CatalogPage({
  space,
  kind,
  go,
  initialField,
  onClearInitialField,
  onViewSourceTools,
}: {
  space: Workspace;
  kind: Kind;
  go: Navigate;
  initialField?: string;
  onClearInitialField?: () => void;
  onViewSourceTools?: (sourceName: string) => void;
}) {
  const { config, tenant, diff } = space;
  const qc = useQueryClient();
  const list = useListView(tenant + "/" + kind);
  const { view, update } = list;
  useEffect(() => {
    if (initialField) {
      update({ field: initialField });
      onClearInitialField?.();
    }
  }, [initialField, onClearInitialField]);
  const [target, setTarget] = useState<RecordItem>();
  const [pingState, setPingState] = useState<Record<string, { ok: boolean; latencyMs?: number; error?: string; testing?: boolean }>>({});
  const info = meta[kind];
  const changes = new Map(diff?.changes.filter(c => c.kind === kind).map(c => [c.name, c.action]));
  const all: RecordItem[] = config[kind];
  const rows = all.filter(row => matches(view.query, keyOf(row), ...fields(row)) &&
    (!view.status || changes.has(keyOf(row))) && (!view.field || fields(row)[1] === view.field));
  const fieldValues = [...new Set(all.map(row => fields(row)[1]).filter(Boolean))];
  const hasChanges = all.some(row => changes.has(keyOf(row)));
  const showStatus = !diff || hasChanges || all.some(row => !row.enabled);
  function sortValue(row: RecordItem) {
    if (view.sort === "name") return keyOf(row);
    if (view.sort === "field") return fields(row)[1];
    return row.updatedAt ?? "";
  }
  rows.sort((a, b) => (view.descending ? -1 : 1) * sortValue(a).localeCompare(sortValue(b), locale, { numeric: true }));
  const remove = useMutation({
    mutationFn: (name: string) => ({
      connections: api.deleteSource, tools: api.deleteTool, apps: api.deleteApp, endpoints: api.deleteEndpoint,
    })[kind](tenant, name),
    onSuccess: async () => {
      setTarget(undefined);
      await qc.invalidateQueries({ queryKey: [kind === "connections" ? "sources" : kind, tenant] });
      toast.success(msg("已从工作区移除"));
    },
    onError: (err: Error) => toast.error(msg("删除失败：{0}", err.message)),
  });
  const testSourceConn = async (sourceName: string) => {
    setPingState(prev => ({ ...prev, [sourceName]: { ok: true, testing: true } }));
    try {
      const res = await api.testStoredSource(tenant, sourceName);
      setPingState(prev => ({ ...prev, [sourceName]: { ok: res.ok, latencyMs: res.latencyMs, error: res.error } }));
      if (res.ok) toast.success(msg("连接 {0} 成功 ({1} ms)", sourceName, res.latencyMs ?? 0));
      else toast.error(res.error ?? msg("连接失败"));
    } catch (err) {
      const errMsg = (err as Error).message;
      setPingState(prev => ({ ...prev, [sourceName]: { ok: false, error: errMsg } }));
      toast.error(msg("连接失败：{0}", errMsg));
    }
  };
  const dependents = target && kind !== "endpoints" ? linked(config, kind, keyOf(target)).map(keyOf) : [];
  if (target && kind === "apps") dependents.push(...config.endpoints.filter(e => names(e.appNamesJson).includes(target.name)).map(keyOf));

  return (
    <section className="directory">
      <div className="page-heading">
        <h1>{info.name}<small aria-live="polite">{list.active ? rows.length + " / " : ""}{config[kind].length}</small></h1>
        <Button onClick={() => go(kind, "new")}><Plus />{info.create}</Button>
      </div>
      {!!all.length && <div className="directory-tools">
        <Filter value={view.query} change={query => update({ query })} label={msg("搜索{0}", info.name)} empty={false} />
        {(fieldValues.length > 1 || view.field) && <Facet label={info.field} values={fieldValues} value={view.field} change={field => update({ field })} />}
        {(hasChanges || view.status) && <Button variant={view.status ? "secondary" : "outline"} aria-pressed={!!view.status}
          disabled={!diff} onClick={() => update({ status: view.status ? "" : "pending" })}>{msg("仅看变更")}</Button>}
        {(view.field || view.status) && <Button variant="ghost" onClick={list.reset}>{msg("重置")}</Button>}
      </div>}
      {kind === "apps" && (
        <Alert>
          <FileCode2 className="size-4" />
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span>
              {msg("MCP-App 资源与工具的绑定关系统一在 YAML 配置中声明（在工具下配置 ui.resource: <资源名>，无需填写本地文件路径）。")}
            </span>
            <Button variant="link" size="fit" className="h-auto p-0 text-xs" onClick={() => go("yaml")}>
              {msg("在 YAML 配置中编辑 →")}
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {kind === "connections" ? (
        rows.length ? (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {rows.map(raw => {
              const src = raw as typeof config.connections[number];
              const related = linked(config, "connections", src.name);
              const ping = pingState[src.name];
              const status = changes.get(src.name);
              const cfg = src.config ?? {};
              const hostStr = cfg.host ? `${cfg.host}${cfg.port ? `:${cfg.port}` : ""}` : String(cfg.project ?? cfg.baseUrl ?? cfg.address ?? "—");
              const dbStr = String(cfg.database ?? cfg.dataset ?? cfg.serviceName ?? "—");
              const userStr = String(cfg.user ?? cfg.username ?? "—");
              return (
                <Card key={src.id} className="flex flex-col justify-between gap-4 p-5 transition hover:border-primary/40">
                  <div className="space-y-3.5">
                    <div className="flex items-start justify-between gap-3">
                      <div className="flex min-w-0 items-center gap-3">
                        <SourceIcon type={src.productId ?? src.type} />
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <button type="button" onClick={() => go("connections", src.id)} className="truncate text-sm font-semibold hover:text-primary">
                              {src.name}
                            </button>
                            <Badge variant="secondary" className="text-3xs">{src.productId ?? src.type}</Badge>
                            {src.capabilities?.slice(0, 3).map((cap) => <Badge key={cap} variant="outline" className="text-3xs font-normal">{cap}</Badge>)}
                            {status && <Badge variant="outline" className="text-3xs text-amber-600 dark:text-amber-400">{msg(status)}</Badge>}
                          </div>
                          <div className="mt-0.5 text-xs text-muted-foreground">
                            {src.updatedAt ? new Date(src.updatedAt).toLocaleString(locale, { dateStyle: "short", timeStyle: "short" }) : "—"}
                          </div>
                        </div>
                      </div>
                      <Badge
                        variant="secondary"
                        className={
                          "shrink-0 gap-1.5 text-2xs " +
                          (src.needsConfiguration
                            ? "text-amber-700 dark:text-amber-300"
                            : !src.enabled
                            ? "text-muted-foreground"
                            : ping?.ok === false
                            ? "text-destructive"
                            : "text-emerald-700 dark:text-emerald-300")
                        }
                      >
                        <span
                          className={
                            "size-1.5 rounded-full " +
                            (src.needsConfiguration
                              ? "bg-amber-500"
                              : !src.enabled
                              ? "bg-muted-foreground"
                              : ping?.ok === false
                              ? "bg-destructive"
                              : "bg-emerald-500")
                          }
                        />
                        {src.needsConfiguration
                          ? msg("待补全")
                          : !src.enabled
                          ? msg("已停用")
                          : ping?.testing
                          ? msg("测试中...")
                          : ping?.ok === false
                          ? msg("连接异常")
                          : ping?.latencyMs !== undefined
                          ? `${msg("健康")} · ${ping.latencyMs}ms`
                          : msg("已启用")}
                      </Badge>
                    </div>

                    <div className="grid grid-cols-2 gap-2.5 rounded-lg bg-muted/50 p-3 text-xs">
                      <div className="min-w-0">
                        <div className="text-2xs text-muted-foreground">{msg("主机 / 地址")}</div>
                        <div className="mt-0.5 truncate text-2xs">{hostStr}</div>
                      </div>
                      <div className="min-w-0">
                        <div className="text-2xs text-muted-foreground">{msg("数据库 / 文件")}</div>
                        <div className="mt-0.5 truncate text-2xs" title={dbStr}>{dbStr}</div>
                      </div>
                      <div className="min-w-0">
                        <div className="text-2xs text-muted-foreground">{msg("账号")}</div>
                        <div className="mt-0.5 truncate text-2xs">{userStr}</div>
                      </div>
                      <div className="min-w-0">
                        <div className="text-2xs text-muted-foreground">{msg("关联工具")}</div>
                        <div className="mt-0.5 text-2xs">{related.length} Tools</div>
                      </div>
                    </div>
                    {ping?.ok === false && ping.error && (
                      <p className="truncate text-2xs text-destructive" title={ping.error}>{ping.error}</p>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
                    <Button size="xs" variant="outline" disabled={!!ping?.testing || src.needsConfiguration} onClick={() => void testSourceConn(src.name)}>
                      <Activity className="size-3" />
                      {ping?.testing ? msg("测试中...") : msg("测试连接")}
                    </Button>
                    <div className="flex items-center gap-1.5">
                      <Button
                        size="xs"
                        variant="secondary"
                        onClick={() => onViewSourceTools ? onViewSourceTools(src.name) : go("tools")}
                      >
                        <Wrench className="size-3" />
                        {msg("查看工具")} ({related.length})
                      </Button>
                      <Button size="xs" variant="outline" onClick={() => go("connections", src.id)}>
                        <Pencil className="size-3" />
                        {msg("配置")}
                      </Button>
                      <Button
                        size="icon-xs"
                        variant="ghost"
                        aria-label={msg("删除") + " " + src.name}
                        onClick={() => { remove.reset(); setTarget(src); }}
                      >
                        <Trash2 className="size-3.5 text-muted-foreground hover:text-destructive" />
                      </Button>
                    </div>
                  </div>
                </Card>
              );
            })}
          </div>
        ) : (
          <div className="sheet-list empty">
            <info.icon />
            {config[kind].length ? <>
              {msg("没有匹配的资源")}
              <Button variant="outline" onClick={list.reset}>{msg("清空筛选")}</Button>
            </> : info.empty}
          </div>
        )
      ) : (
      <div ref={list.frame} className="sheet-list list-frame" data-status={showStatus}>
        {!!all.length && <Table data-kind={kind} className="catalog-table" aria-label={info.name}>
          <TableHeader><TableRow>
            <SortHead list={list} column="name" label={msg("名称")} />
            <SortHead list={list} column="field" label={info.field} />
            <TableHead>{info.relation}</TableHead><TableHead>{msg("变更状态")}</TableHead>
            <SortHead list={list} column="time" label={msg("更新时间")} />
            <TableHead className="text-right">{msg("操作")}</TableHead>
          </TableRow></TableHeader>
          <TableBody>
        {pageOf(rows, view).map(item => {
          const name = keyOf(item);
          const [sub, field] = fields(item);
          const related = linked(config, kind, name);
          const prebuiltList = "toolNamesJson" in item ? prebuiltBindings(item.prebuiltToolsJson) : [];
          const prebuiltCount = prebuiltList.length;
          const status = changes.get(name);
          const editLabel = msg("编辑 HTML");
          return (
            <TableRow
              className="entry cursor-pointer"
              key={item.id}
              onClick={e => {
                if ((e.target as HTMLElement).closest("button,a,[role=menuitem],[data-radix-popper-content-wrapper]")) return;
                go(kind, item.id);
              }}
            >
              <TableCell>
              <Button variant="surface" size="fit" className="entity" title={[name, sub].filter(Boolean).join(" · ")} onClick={() => go(kind, item.id)}>
                {kind === "tools" && <span className="entity-mark" data-kind="tools" aria-hidden="true"><Wrench /></span>}
                {kind === "apps" && <span className="entity-mark" data-kind="apps" aria-hidden="true"><Files /></span>}
                {kind === "endpoints" && <span className="entity-mark" data-kind="endpoints" aria-hidden="true"><Waypoints /></span>}
                <span className="entity-label"><b>{name}</b>{sub && sub !== name && <small>{sub}</small>}</span>
              </Button>
              </TableCell>
              <TableCell title={field}>{kind === "apps" ? <Badge variant="outline" className="text-2xs font-normal">{appTypeLabel(field)}</Badge> : <code>{kind === "tools" && field && <SourceIcon type={config.connections.find(s => s.name === field)?.type ?? ""} />}{field || "—"}</code>}</TableCell>
              <TableCell>
              <span className="related">
                {related.length + prebuiltCount > 1 ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button size="sm" variant="ghost" className="relation-trigger" aria-label={msg("查看 {0} 的全部关联", name)}>{related.length + prebuiltCount} {msg("项关联")}<ChevronDown /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent className="relation-menu" align="start" sideOffset={6} collisionPadding={12}>
                      <DropdownMenuLabel>{info.relation} · {related.length + prebuiltCount}</DropdownMenuLabel>
                      <DropdownMenuSeparator />
                      {related.map(row => <DropdownMenuItem key={row.id} onSelect={() => go(kind === "tools" ? "endpoints" : "tools", row.id)}>
                        {kind === "tools" ? <Waypoints /> : <Wrench />}
                        <span>{keyOf(row)}</span>
                      </DropdownMenuItem>)}
                      {prebuiltList.map(binding => <DropdownMenuItem key={binding.sourceName + "/" + binding.toolName} onSelect={() => go("endpoints", item.id)}>
                        <Wrench /><span>{binding.name || binding.toolName}<small>{msg("预置 ·")} {binding.sourceName}</small></span>
                      </DropdownMenuItem>)}
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : related.length ? <Button variant="link" size="fit" onClick={() => go(kind === "tools" ? "endpoints" : "tools", related[0].id)}>{keyOf(related[0])}</Button>
                  : prebuiltCount ? <Button variant="link" size="fit" onClick={() => go("endpoints", item.id)}>{prebuiltList[0].name || prebuiltList[0].toolName}</Button> : "—"}
              </span></TableCell>
              <TableCell>
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className={"state " + (status ? "changed" : !diff ? "inactive" : "")}>
                    {!diff ? msg("未知") : status ? msg(status) : msg("无变更")}
                  </span>
                  {!item.enabled && <Badge variant="outline" className="px-1.5 py-0 text-3xs text-muted-foreground">{msg("已停用")}</Badge>}
                </div>
              </TableCell>
              <TableCell className="text-xs tabular-nums text-muted-foreground" title={item.updatedAt && new Date(item.updatedAt).toLocaleString(locale)}>
                {item.updatedAt ? new Date(item.updatedAt).toLocaleString(locale, { dateStyle: "short", timeStyle: "short" }) : "—"}
              </TableCell>
              <TableCell>
              <div className="entry-actions">
                {kind === "apps" && <Button size="icon" variant="ghost" title={editLabel} aria-label={editLabel + " " + name} onClick={() => go("apps", item.id)}><Pencil /></Button>}
                {"toolNamesJson" in item && <>
                  <Button size="icon" variant="ghost" title={msg("复制地址")} aria-label={msg("复制地址")} onClick={() => copyText(urlFor(tenant, name))}><Copy /></Button>
                  <Button size="icon" variant="ghost" title={msg("调试线上端点")} aria-label={msg("调试线上端点")} disabled={!diff?.liveEndpoints.has(name)} onClick={() => go("playground", name)}><Play /></Button>
                </>}
                <DropdownMenu>
                  <DropdownMenuTrigger asChild><Button size="icon" variant="ghost" aria-label={name + msg(" 的操作")}><Ellipsis /></Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    {kind === "apps" && <DropdownMenuItem onSelect={() => go("apps", item.id)}><Pencil />{editLabel}</DropdownMenuItem>}
                    <DropdownMenuItem onSelect={() => copyText(name)}><Copy />{msg("复制名称")}</DropdownMenuItem>
                    <DropdownMenuItem variant="destructive" onSelect={() => { remove.reset(); setTarget(item); }}><Trash2 />{msg("删除")}</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div></TableCell>
            </TableRow>
          );
        })}
          </TableBody>
        </Table>}
        <Pagination list={list} total={rows.length} />
        {!rows.length && <div className="empty">
          <info.icon />
          {config[kind].length ? <>
            {msg("没有匹配的资源")}
            <Button variant="outline" onClick={list.reset}>{msg("清空筛选")}</Button>
          </> : info.empty}
        </div>}
      </div>
      )}
      {kind === "tools" && !all.length && (
        <p className="text-xs text-muted-foreground">
          {msg("数据库预置工具可直接在")}
          <Button variant="link" size="fit" className="mx-1 text-xs" onClick={() => go("endpoints")}>{msg("MCP 端点")}</Button>
          {msg("中按数据源授权。")}
        </p>
      )}
      <Dialog open={!!target} onOpenChange={open => { if (!open && !remove.isPending) setTarget(undefined); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("删除 {0}？", target ? keyOf(target) : "")}</DialogTitle>
            <DialogDescription>{msg("将从当前工作区移除")}{info.name}{msg("。线上服务在工作区发布前保持不变。")}</DialogDescription>
          </DialogHeader>
          {dependents.length > 0 && <p className="text-sm text-destructive">{msg("仍被以下资源引用：")}{dependents.join(msg("、"))}</p>}
          {remove.error && <p role="alert">{remove.error.message}</p>}
          <DialogFooter>
            <Button variant="outline" disabled={remove.isPending} onClick={() => setTarget(undefined)}>{msg("取消")}</Button>
            <Button variant="destructive" disabled={remove.isPending} onClick={() => target && remove.mutate(keyOf(target))}>{msg("确认删除")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}
