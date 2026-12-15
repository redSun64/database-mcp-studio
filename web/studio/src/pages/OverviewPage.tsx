import { msg, locale } from "@/lib/i18n";
import { AuditDetail } from "@/components/AuditDetail";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Filter, matches } from "@/components/Filter";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Check, ChevronRight, Copy, GitBranch, LockKeyhole, Unlock, Play, Plus, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { api } from "@/lib/api";
import { SourceIcon } from "@/components/SourcePicker";
import { copyText, keyOf, kinds, meta, names, prebuiltBindings, urlFor, type Kind, type Navigate, type Workspace } from "@/lib/workspace";

export function Changes({ space, go }: { space: Workspace; go?: Navigate }) {
  if (!space.diff) return <p className="notice">{space.loading ? msg("正在读取草稿…") : msg("无法核对线上版本，请刷新后重试。")}</p>;
  if (!space.diff.changes.length) return <p className="notice"><Check size={16} />{space.live ? msg("草稿与线上版本一致") : msg("还没有已保存的配置")}</p>;
  return (
    <div className="changes">
      {space.diff.changes.map(change => {
        const item = space.config[change.kind].find(row => keyOf(row) === change.name);
        return <Button variant="surface" size="fit" key={change.kind + "/" + change.name} disabled={!item || !go} onClick={() => go?.(change.kind, item?.id)}>
          <small>{msg(change.action)}</small><span>{meta[change.kind].name}</span><code>{change.name}</code>
          {item && go && <ChevronRight size={14} />}
        </Button>;
      })}
    </div>
  );
}

function Node({ kind, title, detail, missing, onOpen }: {
  kind: Kind; title: string; detail: string; missing?: boolean; onOpen: () => void;
}) {
  const Icon = meta[kind].icon;
  return <Button variant="surface" size="fit" className={"map-node entity " + (missing ? "missing" : "")} onClick={onOpen}>
    {kind === "connections" ? <SourceIcon type={detail} /> : <span className={"glyph " + kind}><Icon /></span>}
    <span><b title={title}>{title}</b><small>{detail}</small></span>
    <ChevronRight size={14} />
  </Button>;
}

function Wires({ rows, edges }: { rows: number; edges: [number, number][] }) {
  return <svg className="wires" aria-hidden="true" viewBox={"0 0 100 " + rows * 100} preserveAspectRatio="none">
    {edges.map(([a, b], i) => <path key={i} vectorEffect="non-scaling-stroke" d={
      "M0 " + a * 100 + " C 48 " + a * 100 + ",52 " + b * 100 + ",100 " + b * 100
    } />)}
  </svg>;
}

function ServiceMap({ space, go }: { space: Workspace; go: Navigate }) {
  const { config, diff, tenant } = space;
  const [slug, setSlug] = useState("");
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const endpoint = config.endpoints.find(e => e.slug === slug) ?? config.endpoints[0];
  if (!endpoint) {
    const next = !config.connections.length ? "connections" : !config.tools.length ? "tools" : "endpoints";
    return <div className="onboard">
      {(["connections", "tools", "endpoints"] as const).map((kind, i) => {
        const info = meta[kind];
        return <Button variant="surface" size="fit" key={kind} data-next={kind === next} onClick={() => go(kind, config[kind].length ? "" : "new")}>
          <span className={"glyph " + kind}><info.icon /></span>
          <strong>{i + 1}. {[msg("连接数据源"), msg("创建工具"), msg("创建端点")][i]}</strong><span>{info.empty}</span>
          <b>{config[kind].length ? msg("查看配置") : msg("开始配置")} <ArrowRight size={14} /></b>
        </Button>;
      })}
    </div>;
  }
  const customTools = names(endpoint.toolNamesJson).map(name => {
    const data = config.tools.find(t => t.name === name);
    return {
      key: `custom-${name}`,
      name,
      detail: data?.description || data?.type || msg("引用缺失"),
      sourceName: data?.sourceName,
      missing: !data,
      targetKind: data ? ("tools" as const) : ("endpoints" as const),
      targetId: data?.id ?? endpoint.id,
    };
  });
  const prebuiltNodes = prebuiltBindings(endpoint.prebuiltToolsJson).map(pb => {
    const exposed = pb.name || pb.toolName;
    const src = config.connections.find(s => s.name === pb.sourceName);
    return {
      key: `pb-${pb.sourceName}-${pb.toolName}`,
      name: exposed,
      detail: msg("预置工具 · {0}", pb.toolName),
      sourceName: pb.sourceName,
      missing: !src,
      targetKind: "endpoints" as const,
      targetId: endpoint.id,
    };
  });
  const allTools = [...customTools, ...prebuiltNodes];
  const searchable = allTools.length > 4;
  const matched = searchable ? allTools.filter(t => matches(filter, t.name, t.detail, t.sourceName ?? "")) : allTools;
  const pages = Math.ceil(matched.length / 4);
  const index = Math.max(0, Math.min(page, pages - 1));
  const graphTools = matched.slice(index * 4, index * 4 + 4);
  const origins = Array.from(new Set(graphTools.map(t => t.sourceName).filter((v): v is string => !!v)));
  const rows = Math.max(1, graphTools.length);
  const step = rows / Math.max(1, origins.length);
  const url = urlFor(tenant, endpoint.slug);
  const online = diff?.liveEndpoints.has(endpoint.slug);
  const apps = Array.from(new Set([
    ...names(endpoint.appNamesJson),
    ...names(endpoint.toolNamesJson).map(n => config.tools.find(t => t.name === n)?.uiResourceName).filter(Boolean),
  ]));
  const affected = diff?.changes.filter(({ kind, name }) => {
    if (kind === "endpoints") return name === endpoint.slug;
    if (kind === "apps") return apps.includes(name);
    if (kind === "tools") return customTools.some(t => t.name === name);
    return allTools.some(t => t.sourceName === name);
  });
  const access = endpoint.authMode === "token" ? "Bearer Token" : msg("公开访问");
  return <section className="service-map">
    <div className="map-bar">
      <div><GitBranch size={17} /><h2>{msg("端点依赖")}</h2>
        {config.endpoints.length === 1 ? (
          <code className="endpoint-slug" title={endpoint.slug}>{endpoint.slug}</code>
        ) : (
          <Choice label={msg("查看端点依赖")} value={endpoint.slug} onChange={value => { setSlug(value); setFilter(""); setPage(0); }}
            options={config.endpoints.map(ep => ({ value: ep.slug, label: ep.slug }))} />
        )}
      </div>
      <div><span className={"state " + (!online || affected?.length ? "changed" : "")}>
          {!diff ? msg("状态未知") : !online ? msg("未上线") : affected?.length ? msg("有 {0} 项关联变更", affected.length) : msg("已上线")}
        </span>
        <Button variant="outline" size="sm" onClick={() => go("endpoints", endpoint.id)}>{msg("配置端点")}</Button>
        {online && <Button size="sm" onClick={() => go("playground", endpoint.slug)}><Play />{msg("调试线上")}</Button>}
      </div>
    </div>
    {searchable && <div className="dependency-filter">
      <Filter label={msg("搜索工具或数据源")} value={filter} change={v => { setFilter(v); setPage(0); }} empty={false} />
      <span>{matched.length} / {allTools.length} {msg("个工具")}</span>
      {pages > 1 && <>
        <Button variant="ghost" size="icon" aria-label={msg("上一页工具")} disabled={!index} onClick={() => setPage(index - 1)}><ChevronRight className="rotate-180" /></Button>
        <span>{index + 1} / {pages}</span>
        <Button variant="ghost" size="icon" aria-label={msg("下一页工具")} disabled={index + 1 >= pages} onClick={() => setPage(index + 1)}><ChevronRight /></Button>
      </>}
    </div>}
    {allTools.length > 0 && !matched.length ? <p role="status" className="empty">{msg("没有匹配的工具或数据源")}</p> : <div className="canvas">
      <div className="graph-columns" aria-hidden="true"><span>{msg("MCP 端点")}</span><span>{msg("授权工具 ·")} {allTools.length}</span><span>{searchable ? msg("本页") : ""}{msg("数据源 ·")} {origins.length}</span></div>
      <div className="graph" style={{ height: Math.max(96, rows * 80) }}>
        <div className="nodes">
          <Node kind="endpoints" title={endpoint.name || endpoint.slug} detail={endpoint.enabled ? access : msg("已停用")}
            onOpen={() => go("endpoints", endpoint.id)} />
        </div>
        <Wires rows={rows} edges={Array.from({ length: rows }, (_, i) => [rows / 2, i + 0.5])} />
        <div className="nodes">
          {graphTools.map((t) => <Node key={t.key} kind="tools" title={t.name} detail={t.detail}
            missing={t.missing} onOpen={() => go(t.targetKind, t.targetId)} />)}
          {!graphTools.length && <Button variant="surface" size="fit" className="add-binding" onClick={() => go("endpoints", endpoint.id)}><Plus />{msg("绑定工具")}</Button>}
        </div>
        <Wires rows={rows} edges={graphTools.flatMap((t, i) => t.sourceName ? [[i + 0.5, (origins.indexOf(t.sourceName) + 0.5) * step] as [number, number]] : [])} />
        <div className="nodes">
          {origins.map(name => {
            const source = config.connections.find(s => s.name === name);
            return <Node key={name} kind="connections" title={name} detail={source?.type || msg("数据源缺失")}
              missing={!source} onOpen={() => go("connections", source?.id)} />;
          })}
        </div>
      </div>
    </div>}
    <div className="map-footer">
      <div>{endpoint.authMode === "token" ? <LockKeyhole size={14} /> : <Unlock size={14} />}
        <span className="shrink-0">{online ? msg("MCP 地址") : msg("待上线地址")}</span><code title={url}>{url}</code><Button variant="ghost" size="icon" aria-label={msg("复制 MCP 地址")} onClick={() => copyText(url)}><Copy /></Button></div>
      <div>{apps.map(name => <Button variant="surface" size="fit" key={name} onClick={() => go("apps", config.apps.find(app => app.name === name)?.id)}>App · {name}</Button>)}</div>
    </div>
  </section>;
}

export function OverviewPage({ space, go, title, publish }: {
  space: Workspace; go: Navigate; title: string; publish: () => void;
}) {
  const { tenant, config, live, diff } = space;
  const logs = useQuery({ queryKey: ["logs", tenant], queryFn: () => api.listAuditLogs(tenant) });
  const [detail, setDetail] = useState<NonNullable<typeof logs.data>[number]>();
  return <div className="home">
    <div className="page-heading">
      <h1>{title}</h1>
      <div className="home-actions">
      <Button size="sm" variant="ghost" onClick={() => { space.refresh(); logs.refetch(); }} disabled={space.fetching || logs.isFetching}>
        <RefreshCw className={space.fetching ? "animate-spin" : ""} />{msg("刷新")}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild><Button size="sm" variant="outline"><Plus />{msg("新建")}</Button></DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-44">
          {kinds.map(kind => {
            const Icon = meta[kind].icon;
            return <DropdownMenuItem key={kind} onSelect={() => go(kind, "new")}><Icon />{meta[kind].name}</DropdownMenuItem>;
          })}
        </DropdownMenuContent>
      </DropdownMenu>
      </div>
    </div>
    <div className="resource-links">{kinds.map(kind => {
          const Icon = meta[kind].icon;
          return <Button variant="surface" size="fit" key={kind} onClick={() => go(kind)}><Icon size={14} />{meta[kind].name} <b>{config[kind].length}</b></Button>;
    })}
    </div>
    <ServiceMap space={space} go={go} />
    <div className="home-lower">
      <section>
        <h2>{msg("命名空间变更")}<Button size="sm" variant="ghost" onClick={() => go("deployments")}>{msg("版本历史")}<ArrowRight /></Button></h2>
        <div className="release-line">
          <strong>{live ? msg("线上 v") + live.version : msg("未发布")}</strong>
          <span>{live ? new Date(live.createdAt).toLocaleString(locale) : msg("保存配置后发布第一个版本")}</span>
          {!!diff?.changes.length && <Button size="sm" onClick={publish}>{msg("审阅 {0} 项", diff.changes.length)}</Button>}
        </div>
        <Changes space={space} go={go} />
      </section>
      <section>
        <h2>{msg("最近活动")}<Button size="sm" variant="ghost" onClick={() => go("logs")}>{msg("查看日志")}<ArrowRight /></Button></h2>
        {!logs.data?.length && <p className="notice">{logs.isError ? msg("读取日志失败") : logs.isPending ? msg("读取中…") : msg("暂无活动")}</p>}
        {logs.data?.slice(0, 5).map(row => <Button variant="surface" size="fit" key={row.id} className="activity" onClick={() => setDetail(row)}>
          <i data-ok={row.status === "ok"} aria-label={row.status === "ok" ? msg("成功") : msg("失败")} />
          <span className="activity-name">{row.action === "deployment.publish" ? msg("发布版本") : row.action === "mcp.tools/call" ? msg("调用工具") : row.action}</span>
          <span title={row.targetId}>{row.action === "deployment.publish" ? row.actor : [row.endpointSlug, row.targetId].filter(Boolean).join(" / ") || row.actor}</span>
          {row.status !== "ok" && <span className="text-destructive">{msg("失败")}</span>}
          <time title={new Date(row.createdAt).toLocaleString(locale)}>{new Date(row.createdAt).toDateString() === new Date().toDateString()
            ? new Date(row.createdAt).toLocaleTimeString(locale, { hour12: false })
            : new Date(row.createdAt).toLocaleString(locale, { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}</time>
        </Button>)}
        <AuditDetail detail={detail} close={() => setDetail(undefined)} />
      </section>
    </div>
  </div>;
}
