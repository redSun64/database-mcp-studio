import { msg, locale } from "@/lib/i18n";
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Ellipsis, Copy, Play, Plus, Trash2, Rows3, Columns3, ChevronDown, ChevronRight, Wrench, Waypoints } from "lucide-react";
import { toast } from "sonner";
import { Filter, matches } from "@/components/Filter";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuCheckboxItem, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Table, TableHeader, TableRow, TableBody, TableHead, TableCell } from "@/components/ui/table";
import { Facet, pageOf, Pagination, SortHead, useListView } from "@/components/ListControls";
import { SourceIcon } from "@/components/SourcePicker";
import { api } from "@/lib/api";
import { copyText, keyOf, linked, meta, names, prebuiltBindings, urlFor, type Kind, type Navigate, type RecordItem, type Workspace } from "@/lib/workspace";

function fields(item: RecordItem) {
  if ("toolNamesJson" in item) return [item.name, item.authMode === "token" ? "Bearer Token" : msg("公开访问")];
  if ("sourceName" in item) return [item.description, item.sourceName];
  if ("uri" in item) return [item.uri, item.type];
  return ["", item.type];
}

export function CatalogPage({ space, kind, go }: { space: Workspace; kind: Kind; go: Navigate }) {
  const { config, tenant, diff } = space;
  const qc = useQueryClient();
  const list = useListView(tenant + "/" + kind);
  const { view, update } = list;
  const [target, setTarget] = useState<RecordItem>();
  const info = meta[kind];
  const changes = new Map(diff?.changes.filter(c => c.kind === kind).map(c => [c.name, c.action]));
  const all: RecordItem[] = config[kind];
  const rows = all.filter(row => matches(view.query, keyOf(row), ...fields(row)) &&
    (!view.status || changes.has(keyOf(row))) && (!view.field || fields(row)[1] === view.field));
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
  });
  const dependents = target && kind !== "endpoints" ? linked(config, kind, keyOf(target)).map(keyOf) : [];
  if (target && kind === "apps") dependents.push(...config.endpoints.filter(e => names(e.appNamesJson).includes(target.name)).map(keyOf));

  return (
    <section className="directory">
      <div className="page-heading">
        <h1>{info.name}<small aria-live="polite">{list.active ? rows.length + " / " : ""}{config[kind].length}</small></h1>
        <Button onClick={() => go(kind, "new")}><Plus />{info.create}</Button>
      </div>
      <div className="directory-tools">
        <Filter value={view.query} change={query => update({ query })} label={msg("搜索{0}", info.name)} empty={false} />
        <Facet label={info.field} values={all.map(row => fields(row)[1])} value={view.field} change={field => update({ field })} />
        <Button variant={view.status ? "secondary" : "outline"} aria-pressed={!!view.status}
          disabled={!diff} onClick={() => update({ status: view.status ? "" : "pending" })}>{msg("仅看变更")}</Button>
        {list.active && <Button variant="ghost" onClick={list.reset}>{msg("重置")}</Button>}
        <Button variant={view.compact ? "secondary" : "outline"} size="icon" aria-pressed={view.compact} title={msg("紧凑行高")} aria-label={msg("紧凑行高")}
          onClick={() => update({ compact: !view.compact, page: view.page })}><Rows3 /></Button>
        <DropdownMenu>
          <DropdownMenuTrigger asChild><Button size="icon" variant="outline" title={msg("列设置")} aria-label={msg("列设置")}><Columns3 /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {Object.entries({ field: info.field, related: info.relation, status: msg("变更状态"), time: msg("更新时间") }).map(([key, label]) =>
              <DropdownMenuCheckboxItem key={key} checked={!view.hidden.includes(key)} onSelect={e => e.preventDefault()}
                onCheckedChange={show => update({ page: view.page, hidden: show ? view.hidden.filter(k => k !== key) : [...view.hidden, key] })}>
                {label}
              </DropdownMenuCheckboxItem>)}
            <DropdownMenuItem onSelect={() => update({ page: view.page, hidden: [] })}>{msg("恢复全部列")}</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div ref={list.frame} className="sheet-list list-frame" data-hidden={view.hidden.join(" ")} data-compact={view.compact}>
        <Table data-kind={kind} className="catalog-table" aria-label={info.name}>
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
          return (
            <TableRow className="entry" key={item.id}>
              <TableCell>
              <Button variant="surface" size="fit" className="entity" title={[name, sub].filter(Boolean).join(" · ")} onClick={() => go(kind, item.id)}>
                {kind === "connections" ? <SourceIcon type={field} /> : <span className={"glyph " + kind}><info.icon /></span>}
                <span><b>{name}</b>{sub && <small>{sub}</small>}</span>
              </Button>
              </TableCell>
              <TableCell title={field}><code>{kind === "tools" && field && <SourceIcon type={config.connections.find(s => s.name === field)?.type ?? ""} />}{field || "—"}</code></TableCell>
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
                        <span>{keyOf(row)}</span><ChevronRight />
                      </DropdownMenuItem>)}
                      {prebuiltList.map(binding => <DropdownMenuItem key={binding.sourceName + "/" + binding.toolName} onSelect={() => go("endpoints", item.id)}>
                        <Wrench /><span>{binding.name || binding.toolName}<small>{msg("预置 ·")} {binding.sourceName}</small></span><ChevronRight />
                      </DropdownMenuItem>)}
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : related.length ? <Button variant="link" size="fit" onClick={() => go(kind === "tools" ? "endpoints" : "tools", related[0].id)}>{keyOf(related[0])}</Button>
                  : prebuiltCount ? <Button variant="link" size="fit" onClick={() => go("endpoints", item.id)}>{prebuiltList[0].name || prebuiltList[0].toolName}</Button> : "—"}
              </span></TableCell>
              <TableCell><span className={"state " + (status ? "changed" : !item.enabled || !diff ? "inactive" : "")}>
                {!item.enabled ? msg("已停用") : !diff ? msg("未知") : status ? msg(status) : msg("无变更")}
              </span></TableCell>
              <TableCell className="text-xs tabular-nums text-muted-foreground" title={item.updatedAt && new Date(item.updatedAt).toLocaleString(locale)}>
                {item.updatedAt ? new Date(item.updatedAt).toLocaleString(locale, { dateStyle: "short", timeStyle: "short" }) : "—"}
              </TableCell>
              <TableCell>
              <div className="entry-actions">
                {"toolNamesJson" in item && <>
                  <Button size="icon" variant="ghost" title={msg("复制地址")} aria-label={msg("复制地址")} onClick={() => copyText(urlFor(tenant, name))}><Copy /></Button>
                  <Button size="icon" variant="ghost" title={msg("调试线上端点")} aria-label={msg("调试线上端点")} disabled={!diff?.liveEndpoints.has(name)} onClick={() => go("playground", name)}><Play /></Button>
                </>}
                <DropdownMenu>
                  <DropdownMenuTrigger asChild><Button size="icon" variant="ghost" aria-label={name + msg(" 的操作")}><Ellipsis /></Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => go(kind, item.id)}>{msg("打开编辑器")}</DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => copyText(name)}><Copy />{msg("复制名称")}</DropdownMenuItem>
                    <DropdownMenuItem variant="destructive" onSelect={() => { remove.reset(); setTarget(item); }}><Trash2 />{msg("删除")}</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div></TableCell>
            </TableRow>
          );
        })}
          </TableBody>
        </Table>
        <Pagination list={list} total={rows.length} />
        {!rows.length && <div className="empty">
          <info.icon />
          {config[kind].length ? <>
            {msg("没有匹配的资源")}
            <Button variant="outline" onClick={list.reset}>{msg("清空筛选")}</Button>
          </> : <>
            {info.empty}
            <Button variant="outline" onClick={() => go(kind, "new")}>{info.create}</Button>
          </>}
        </div>}
      </div>
      {kind === "tools" && (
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
            <DialogDescription>{msg("将从当前工作区移除")}{info.name}{msg("。线上服务在命名空间发布前保持不变。")}</DialogDescription>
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
