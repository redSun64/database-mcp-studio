import { msg, locale } from "@/lib/i18n";
import { englishSchemas } from "@/lib/schema-labels";
import { useDraft } from "@/hooks/use-draft";
import { isValidSlug } from "@/lib/slug";
import { names, prebuiltBindings, urlFor } from "@/lib/workspace";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { EndpointItem, PrebuiltToolBinding } from "@toolbox-studio/shared";
import { Disclosure } from "@/components/Disclosure";
import { SourceIcon } from "@/components/SourcePicker";
import { Filter, matches } from "@/components/Filter";
import { Copy, KeyRound, Play, Rocket, ShieldCheck, X } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";

async function copy(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.success(msg("已复制") + label);
  } catch {
    toast.error(msg("无法访问剪贴板，请手动复制"));
  }
}

export function EndpointsPage({
  tenant,
  onTry,
  onPublish,
  liveEndpoints,
  pending,
  item,
}: {
  tenant: string;
  item?: EndpointItem;
  liveEndpoints?: ReadonlySet<string>;
  pending: boolean;
  onPublish?: () => void;
  onTry: (slug: string) => void;
}) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });
  const schemas = useQuery({ queryKey: ["schemas"], queryFn: api.getSchemas, select: locale === "en" ? englishSchemas : undefined });
  const tools = useQuery({ queryKey: ["tools", tenant], queryFn: () => api.listTools(tenant) });
  const apps = useQuery({ queryKey: ["apps", tenant], queryFn: () => api.listApps(tenant) });
  const endpoints = useQuery({ queryKey: ["endpoints", tenant], queryFn: () => api.listEndpoints(tenant) });

  const [slug, setSlug] = useState(item?.slug ?? "");
  const [name, setName] = useState(item?.name ?? "");
  const [description, setDescription] = useState(item?.description ?? "");
  const [selectedTools, setSelectedTools] = useState<string[]>(() => names(item?.toolNamesJson ?? "[]"));
  const [selectedPrebuilt, setSelectedPrebuilt] = useState<PrebuiltToolBinding[]>(() => prebuiltBindings(item?.prebuiltToolsJson));
  const [selectedApps, setSelectedApps] = useState<string[]>(() => names(item?.appNamesJson ?? "[]"));
  const [authMode, setAuthMode] = useState<"token" | "none">(item?.authMode ?? "token");
  const [activeSlug, setActiveSlug] = useState<string | null>(item?.slug ?? null);
  const isLive = !!activeSlug && !!liveEndpoints?.has(activeSlug);
  const draft = useDraft(JSON.stringify([slug, name, description, selectedTools, selectedPrebuilt, selectedApps, authMode]));
  const [newTokenName, setNewTokenName] = useState(msg("默认客户端"));
  const [revealedToken, setRevealedToken] = useState<string | null>(null);

  const tokensQuery = useQuery({
    queryKey: ["tokens", tenant, activeSlug],
    queryFn: () => api.listTokens(tenant, activeSlug!),
    enabled: !!activeSlug,
  });

  const [version, setVersion] = useState(item?.updatedAt ?? "new");
  const slugValue = slug.trim();
  const slugError = !activeSlug && slugValue && !isValidSlug(slugValue)
    ? msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。")
    : "";
  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      const value = slug.trim();
      if (!activeSlug) {
        if (!isValidSlug(value)) {
          throw new Error(msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。"));
        }
        if (endpoints.data?.some(e => e.slug === value)) {
          throw new Error(msg("端点标识「{0}」已存在，请使用其他标识。", value));
        }
      }
      return api.upsertEndpoint(tenant, version, {
        slug: value,
        name,
        description,
        toolNames: selectedTools,
        prebuiltTools: selectedPrebuilt,
        appNames: selectedApps,
        authMode,
        enabled: item?.enabled ?? true,
      });
    },
    onSuccess: (ep, _, saved) => {
      setVersion(ep.updatedAt ?? "new");
      draft.saved(saved);
      qc.invalidateQueries({ queryKey: ["endpoints", tenant] });
      setActiveSlug(ep.slug);
      toast.success(msg("端点「{0}」已保存，发布后对客户端生效", ep.slug));
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const createTokMut = useMutation({
    mutationFn: (target: string) => api.createToken(tenant, target, newTokenName),
    onSuccess: (res, target) => {
      qc.invalidateQueries({ queryKey: ["tokens", tenant, target] });
      if (target !== activeSlug) return;
      setRevealedToken(res.token);
      toast.success(msg("已签发新的端点访问凭据"));
    },
    onError: (err: Error) => toast.error(msg("签发失败：{0}", err.message)),
  });

  const revokeTokMut = useMutation({
    mutationFn: (tokenId: string) => api.revokeToken(tenant, activeSlug!, tokenId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["tokens", tenant, activeSlug] });
      toast.success(msg("凭据已吊销"));
    },
    onError: (err: Error) => toast.error(msg("操作失败：{0}", err.message)),
  });

  const toggleItem = (list: string[], setList: (v: string[]) => void, target: string) => {
    setList(list.includes(target) ? list.filter((x) => x !== target) : [...list, target]);
  };

  const togglePrebuilt = (sourceName: string, toolName: string) => {
    const exists = selectedPrebuilt.some(
      (b) => b.sourceName === sourceName && b.toolName === toolName
    );
    if (exists) {
      setSelectedPrebuilt(
        selectedPrebuilt.filter(
          (b) => !(b.sourceName === sourceName && b.toolName === toolName)
        )
      );
      return;
    }
    const taken = new Set<string>([
      ...(tools.data ?? []).map((t) => t.name),
      ...selectedPrebuilt.map((b) => b.name || b.toolName),
    ]);
    let exposed = toolName;
    if (taken.has(exposed)) {
      exposed = `${sourceName}_${toolName}`;
      let suffix = 2;
      while (taken.has(exposed)) {
        exposed = `${sourceName}_${toolName}_${suffix++}`;
      }
    }
    setSelectedPrebuilt([...selectedPrebuilt, { sourceName, toolName, name: exposed }]);
  };

  const categoryText = (cat: string) => {
    if (cat === "schema") return msg("结构探索");
    if (cat === "query") return msg("动态查询");
    return msg("运维诊断");
  };

  const [search, setSearch] = useState("");
  const visibleTools = (tools.data ?? []).filter(t => matches(search, t.name, t.type, t.sourceName, t.description));
  const groups = (sources.data ?? []).map(src => {
    const all = schemas.data?.prebuiltTools?.[src.type] ?? [];
    const catalog = all.filter(pb => matches(search, src.name, src.type, pb.toolName, pb.label, pb.description));
    return { src, catalog, total: all.length };
  }).filter(group => group.catalog.length);
  const totalToolCount = selectedTools.length + selectedPrebuilt.length;
  const estSchemaTokens = totalToolCount * 145;
  const [clientTab, setClientTab] = useState<"cursor" | "claude" | "adk" | "langgraph">("cursor");

  const address = urlFor(tenant, slug);
  const epName = `${tenant}-${activeSlug || slug || "endpoint"}`;
  const epUrl = `${window.location.origin}/mcp/${tenant}/${activeSlug || slug || "<slug>"}`;
  const clientConfigJson = JSON.stringify(
    {
      mcpServers: {
        [epName]: {
          url: epUrl,
          headers:
            authMode === "token"
              ? { Authorization: "Bearer <YOUR_ENDPOINT_TOKEN>" }
              : undefined,
        },
      },
    },
    null,
    2
  );
  const clientSnippets: Record<"cursor" | "claude" | "adk" | "langgraph", string> = {
    cursor: clientConfigJson,
    claude: JSON.stringify(
      {
        mcpServers: {
          [epName]: {
            command: "npx",
            args:
              authMode === "token"
                ? ["-y", "mcp-remote", epUrl, "--header", "Authorization: Bearer <YOUR_ENDPOINT_TOKEN>"]
                : ["-y", "mcp-remote", epUrl],
          },
        },
      },
      null,
      2,
    ),
    adk: `from toolbox_core import ToolboxSyncClient\n\nwith ToolboxSyncClient("${window.location.origin}/mcp/${tenant}") as client:\n    tools = client.load_toolset("${activeSlug || slug || "<slug>"}")\n    print(f"Loaded {len(tools)} tools")`,
    langgraph: `from langchain_mcp_adapters.client import MultiServerMCPClient\n\nclient = MultiServerMCPClient({\n    "${epName}": {\n        "url": "${epUrl}",\n        "transport": "streamable_http",\n    }\n})\ntools = await client.get_tools()`,
  };

  return (
    <div className="space-y-5">
      <div className="page-heading">
        <div className="flex flex-wrap items-center gap-2">
          <h1>{activeSlug || msg("新建 MCP 端点")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
          {activeSlug && (
            <span className={"state " + (isLive && !pending ? "" : "changed")}>
              {!isLive ? msg("未上线") : pending ? msg("待发布变更") : msg("已上线")}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {activeSlug && (!isLive || pending) && onPublish && (
            <Button size="sm" onClick={onPublish} disabled={draft.dirty}>
              <Rocket className="size-3.5" />
              {msg("发布上线")}
            </Button>
          )}
          {activeSlug && isLive && (
            <Button size="sm" variant="outline" onClick={() => onTry(activeSlug)}>
              <Play className="size-3.5" />
              {msg("端点调试")}
            </Button>
          )}
        </div>
      </div>
      <div className="endpoint-design">
        <aside className="sheet-list">
          <h2>{msg("接入信息")}</h2>
          {slug && <>
          <code>{address}</code>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" className="flex-1" disabled={!slug} onClick={() => copy(address, msg("端点地址"))}>
              <Copy className="size-3.5" />{msg("复制地址")}
            </Button>
            <Button size="sm" variant="outline" className="flex-1" disabled={!slug} onClick={() => copy(clientConfigJson, msg("客户端配置"))}>
              <Copy className="size-3.5" />{msg("复制客户端配置")}
            </Button>
          </div>
            <Disclosure title={msg("MCP 客户端接入配置示例")}>
              <div className="mt-2 space-y-2">
                <Tabs value={clientTab} onValueChange={v => setClientTab(v as typeof clientTab)}>
                  <TabsList className="h-7 w-full">
                    <TabsTrigger value="cursor" className="text-2xs">Cursor</TabsTrigger>
                    <TabsTrigger value="claude" className="text-2xs">Claude</TabsTrigger>
                    <TabsTrigger value="adk" className="text-2xs">ADK</TabsTrigger>
                    <TabsTrigger value="langgraph" className="text-2xs">LangGraph</TabsTrigger>
                  </TabsList>
                </Tabs>
                <pre className="max-h-56 overflow-auto rounded-md border bg-muted/40 p-2.5 font-mono text-2xs">
                  {clientSnippets[clientTab]}
                </pre>
                <Button size="xs" variant="outline" className="w-full" onClick={() => copy(clientSnippets[clientTab], msg("客户端配置"))}>
                  <Copy className="size-3" />{msg("复制当前配置")}
                </Button>
              </div>
            </Disclosure>
          </>}
          {totalToolCount > 0 && <details>
          <summary className="cursor-pointer text-sm">{msg("授权工具 ·")} {totalToolCount}</summary>
          {selectedTools.map(tool => <code className="flex items-center justify-between gap-1" key={tool}>{tool}
            <Button size="icon" variant="ghost" aria-label={msg("移除工具 ") + tool} onClick={() => toggleItem(selectedTools, setSelectedTools, tool)}><X /></Button>
          </code>)}
          {selectedPrebuilt.map(pb => (
            <code key={`pb-${pb.sourceName}-${pb.toolName}`} className="flex items-center justify-between gap-2">
              <span className="truncate">{pb.name || pb.toolName}</span>
              <span className="font-sans text-xs text-muted-foreground">{msg("预置 ·")} {pb.sourceName}</span>
              <Button size="icon" variant="ghost" aria-label={msg("移除预置工具 ") + (pb.name || pb.toolName)} onClick={() => togglePrebuilt(pb.sourceName, pb.toolName)}><X /></Button>
            </code>
          ))}
          </details>}
          {selectedApps.length > 0 && <details>
          <summary className="cursor-pointer text-sm">MCP Apps · {selectedApps.length}</summary>
          {selectedApps.map(app => <code className="flex items-center justify-between gap-1" key={app}>{app}
            <Button size="icon" variant="ghost" aria-label={msg("移除应用 ") + app} onClick={() => toggleItem(selectedApps, setSelectedApps, app)}><X /></Button>
          </code>)}
          </details>}
          <p>{authMode === "token" ? msg("客户端需携带访问凭据。") : msg("公开端点无需凭据即可访问。")} {msg("配置发布后生效。")}</p>
        </aside>
        <Card>
          <Tabs key={activeSlug ?? ""} defaultValue="config">
            <CardHeader className="pb-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <TabsList variant="line" className="endpoint-tabs">
                  <TabsTrigger value="config">{msg("基本配置")}</TabsTrigger>
                  <TabsTrigger value="tools">{msg("工具授权 (")}{totalToolCount})</TabsTrigger>
                  {activeSlug && <TabsTrigger value="tokens">{msg("访问凭据")}</TabsTrigger>}
                </TabsList>
              </div>
            </CardHeader>

            <CardContent>
              <TabsContent value="config" className="space-y-4 pt-2">
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="ep-slug">{msg("端点标识（Slug）")}</Label>
                    <Input
                      id="ep-slug"
                      value={slug}
                      disabled={!!activeSlug || saveMut.isPending}
                      onChange={(e) => {
                        const next = e.target.value;
                        if (name === slug) setName(next);
                        setSlug(next);
                      }}
                      required
                      className="font-mono"
                      aria-invalid={!!slugError || undefined}
                    />
                    {slugError && <p role="alert" className="text-2xs text-destructive">{slugError}</p>}
                  </div>
                  <div className="space-y-1.5">
                    <Label>{msg("访问鉴权方式")}</Label>
                    <Select value={authMode} onValueChange={(v) => setAuthMode(v as "token" | "none")}>
                      <SelectTrigger aria-label={msg("访问鉴权方式")} className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="token">{msg("Bearer Token 鉴权（推荐）")}</SelectItem>
                        <SelectItem value="none">{msg("公开访问（无需凭据）")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="ep-name">{msg("展示名称")}</Label>
                  <Input id="ep-name" required value={name} onChange={(e) => setName(e.target.value)} />
                </div>

                <div className="space-y-2">
                  <Label htmlFor="ep-description">{msg("服务说明")}</Label>
                  <Input id="ep-description" value={description} onChange={e => setDescription(e.target.value)} />
                </div>
                {!activeSlug && !totalToolCount && <p className="text-xs text-muted-foreground">{msg("在「工具授权」中选择要开放的工具。")}</p>}
                {(apps.data ?? []).length > 0 && (
                  <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <Label>MCP Apps ({selectedApps.length})</Label>
                      <span className="text-2xs text-muted-foreground">
                        {msg("选择随此端点暴露的交互界面资源")}
                      </span>
                    </div>
                    <ScrollArea className="pick-list">
                      <div className="space-y-2">
                        {(apps.data ?? []).map((app) => (
                          <div key={app.id} className="flex items-center justify-between gap-2">
                            <label className="flex cursor-pointer items-center gap-2 text-xs">
                              <Checkbox
                                checked={selectedApps.includes(app.name)}
                                onCheckedChange={() =>
                                  toggleItem(selectedApps, setSelectedApps, app.name)
                                }
                              />
                              <span className="font-medium">{app.name}</span>
                            </label>
                            <Badge variant="outline" className="text-3xs">
                              {app.type}
                            </Badge>
                          </div>
                        ))}
                      </div>
                    </ScrollArea>
                  </div>
                )}

              </TabsContent>
              <TabsContent value="tools" className="space-y-4 pt-2">
                <Filter label={msg("搜索工具、类型或数据源")} value={search} change={setSearch} empty={!visibleTools.length && !groups.length} />
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Label>{msg("自定义工具 (")}{selectedTools.length})</Label>
                    <Badge variant="secondary" className="text-2xs font-normal">
                      {msg("预估上下文")} ~{estSchemaTokens} tokens
                    </Badge>
                  </div>
                  <ScrollArea className="pick-list">
                    <div className="space-y-2">
                      {visibleTools.map((t) => (
                        <div key={t.id} className="flex items-center justify-between gap-2">
                          <label className="flex items-center gap-2 text-xs cursor-pointer">
                            <Checkbox
                              checked={selectedTools.includes(t.name)}
                              onCheckedChange={() =>
                                toggleItem(selectedTools, setSelectedTools, t.name)
                              }
                            />
                            <span className="font-medium">{t.name}</span>
                          </label>
                          <div className="flex items-center gap-1">
                            <Badge variant="outline" className="text-3xs">
                              {t.type}
                            </Badge>
                            {t.uiResourceName && (
                              <Badge variant="secondary" className="text-3xs">
                                UI: {t.uiResourceName}
                              </Badge>
                            )}
                          </div>
                        </div>
                      ))}
                      {!visibleTools.length && !!tools.data?.length && <p className="text-xs text-muted-foreground">{msg("未匹配自定义工具")}</p>}
                      {(tools.data ?? []).length === 0 && (
                        <p className="text-xs text-muted-foreground">{msg("暂无自定义工具，可在「自定义工具」创建，或直接从下方勾选预置工具。")}</p>
                      )}
                    </div>
                  </ScrollArea>
                </div>

                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Label>{msg("预置数据库工具 (")}{selectedPrebuilt.length})</Label>
                    <span className="text-2xs text-muted-foreground">
                      {msg("免写 SQL，按数据源直接开放 list_tables、execute_sql 等内置能力")}
                    </span>
                  </div>
                  <div className="space-y-2.5">
                    {groups.map(({ src, catalog, total }) => {
                      const selectedCount = selectedPrebuilt.filter((b) => b.sourceName === src.name).length;
                      return (
                        <Disclosure key={src.id + String(!!search)} defaultOpen={!!search || selectedCount > 0 || (sources.data?.length ?? 0) <= 2}
                          className="rounded-md border bg-card" title={<>
                            <SourceIcon type={src.type} />
                            <span className="truncate" title={src.name}>{src.name}</span>
                            <span className="ml-auto shrink-0 text-muted-foreground">{msg("已选")} {selectedCount} / {total}</span>
                          </>}>
                          <ScrollArea className="border-t px-3 py-2 [&_[data-slot=scroll-area-viewport]]:max-h-60 [&_[data-slot=scroll-area-viewport]>div]:!block">
                            <div className="space-y-2.5">
                              {catalog.map((pb) => {
                                const binding = selectedPrebuilt.find(
                                  (b) => b.sourceName === src.name && b.toolName === pb.toolName
                                );
                                const checked = !!binding;
                                return (
                                  <div key={pb.toolName} className="flex items-start justify-between gap-3">
                                    <label className="flex min-w-0 flex-1 cursor-pointer items-start gap-2">
                                      <Checkbox
                                        className="mt-0.5"
                                        checked={checked}
                                        onCheckedChange={() => togglePrebuilt(src.name, pb.toolName)}
                                      />
                                      <div className="min-w-0 space-y-0.5">
                                        <div className="flex flex-wrap items-center gap-1.5 text-xs">
                                          <span className="font-medium">{pb.toolName}</span>
                                          <span className="text-muted-foreground">· {pb.label.replace(/\s*\([^)]*\)\s*$/, "")}</span>
                                          {checked && binding?.name && binding.name !== pb.toolName && (
                                            <Badge variant="secondary" className="text-3xs">
                                              {msg("暴露为")} {binding.name}
                                            </Badge>
                                          )}
                                        </div>
                                        <p className="text-2xs leading-snug text-muted-foreground">
                                          {pb.description}
                                        </p>
                                      </div>
                                    </label>
                                    <div className="flex shrink-0 items-center gap-1">
                                      <Badge variant="outline" className="text-3xs font-normal">
                                        {categoryText(pb.category)}
                                      </Badge>
                                      {pb.readOnly ? (
                                        <Badge variant="outline" className="text-3xs font-normal">
                                          {msg("只读")}
                                        </Badge>
                                      ) : (
                                        <Badge variant="secondary" className="text-3xs font-normal">
                                          {msg("可执行写操作")}
                                        </Badge>
                                      )}
                                    </div>
                                  </div>
                                );
                              })}
                            </div>
                          </ScrollArea>
                        </Disclosure>
                      );
                    })}
                    {(sources.data ?? []).filter((s) => (schemas.data?.prebuiltTools?.[s.type]?.length ?? 0) > 0).length === 0 && (
                      <p className="rounded-md border p-3 text-xs text-muted-foreground">
                        {msg("当前工作区暂无支持预置工具的数据库数据源，可先前往「数据源」添加 SQLite / PostgreSQL / MySQL 等连接。")}
                      </p>
                    )}
                  </div>
                </div>

                {(apps.data ?? []).length > 0 && (
                  <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <Label>MCP Apps ({selectedApps.length})</Label>
                      <span className="text-2xs text-muted-foreground">
                        {msg("选择随此端点暴露的交互界面资源")}
                      </span>
                    </div>
                    <ScrollArea className="pick-list">
                      <div className="space-y-2">
                        {(apps.data ?? []).map((app) => (
                          <div key={app.id} className="flex items-center justify-between gap-2">
                            <label className="flex cursor-pointer items-center gap-2 text-xs">
                              <Checkbox
                                checked={selectedApps.includes(app.name)}
                                onCheckedChange={() =>
                                  toggleItem(selectedApps, setSelectedApps, app.name)
                                }
                              />
                              <span className="font-medium">{app.name}</span>
                            </label>
                            <Badge variant="outline" className="text-3xs">
                              {app.type}
                            </Badge>
                          </div>
                        ))}
                      </div>
                    </ScrollArea>
                  </div>
                )}

              </TabsContent>
              <TabsContent value="tokens" className="space-y-4 pt-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    value={newTokenName}
                    onChange={(e) => setNewTokenName(e.target.value)}
                    placeholder={msg("凭据名称（例如：Claude Desktop）")}
                    className="max-w-xs"
                  />
                  <Button onClick={() => activeSlug && createTokMut.mutate(activeSlug)} disabled={!activeSlug || createTokMut.isPending}>
                    <KeyRound className="size-4" />
                    {msg("签发新 Token")}
                  </Button>
                </div>

                {revealedToken && (
                  <Alert>
                    <ShieldCheck className="size-4" />
                    <AlertTitle>{msg("请立即保存凭据（仅展示一次）")}</AlertTitle>
                    <AlertDescription className="mt-1 flex flex-wrap items-center justify-between gap-2">
                      <code className="font-mono text-xs select-all">{revealedToken}</code>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          void copy(revealedToken, "Token");
                        }}
                      >
                        {msg("复制")}
                      </Button>
                    </AlertDescription>
                  </Alert>
                )}

                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{msg("名称")}</TableHead>
                      <TableHead>{msg("前缀")}</TableHead>
                      <TableHead>{msg("状态")}</TableHead>
                      <TableHead className="text-right">{msg("操作")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(tokensQuery.data ?? []).length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={4} className="text-center text-xs text-muted-foreground">
                          {msg("尚未签发访问凭据")}
                        </TableCell>
                      </TableRow>
                    ) : (
                      (tokensQuery.data ?? []).map((tok) => (
                        <TableRow key={tok.id}>
                          <TableCell className="text-xs font-medium">{tok.name}</TableCell>
                          <TableCell className="font-mono text-xs">{tok.tokenPrefix}...</TableCell>
                          <TableCell>
                            <Badge variant={tok.revokedAt ? "destructive" : "secondary"}>
                              {tok.revokedAt ? msg("已吊销") : msg("有效")}
                            </Badge>
                          </TableCell>
                          <TableCell className="text-right">
                            {!tok.revokedAt && (
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={revokeTokMut.isPending}
                                onClick={async () => {
                                  if (await ask({ title: msg("吊销凭据「{0}」？", tok.name), description: msg("使用该凭据的客户端将立即失去访问权限，吊销后无法恢复。"), action: msg("确认吊销") })) revokeTokMut.mutate(tok.id);
                                }}
                              >
                                {msg("吊销")}
                              </Button>
                            )}
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
                {(apps.data ?? []).length > 0 && (
                  <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <Label>MCP Apps ({selectedApps.length})</Label>
                      <span className="text-2xs text-muted-foreground">
                        {msg("选择随此端点暴露的交互界面资源")}
                      </span>
                    </div>
                    <ScrollArea className="pick-list">
                      <div className="space-y-2">
                        {(apps.data ?? []).map((app) => (
                          <div key={app.id} className="flex items-center justify-between gap-2">
                            <label className="flex cursor-pointer items-center gap-2 text-xs">
                              <Checkbox
                                checked={selectedApps.includes(app.name)}
                                onCheckedChange={() =>
                                  toggleItem(selectedApps, setSelectedApps, app.name)
                                }
                              />
                              <span className="font-medium">{app.name}</span>
                            </label>
                            <Badge variant="outline" className="text-3xs">
                              {app.type}
                            </Badge>
                          </div>
                        ))}
                      </div>
                    </ScrollArea>
                  </div>
                )}

              </TabsContent>
              <div className="form-actions mt-4">
                {(!slug.trim() || !name.trim()) && <span className="self-center text-xs text-muted-foreground">{msg("请先填写标识和展示名称")}</span>}
                <Button onClick={() => saveMut.mutate()} disabled={saveMut.isPending || !slug.trim() || !name.trim()}>
                  {saveMut.isPending ? msg("保存中...") : msg("保存端点配置")}
                </Button>
              </div>
            </CardContent>
          </Tabs>
        </Card>
      </div>
    </div>
  );
}
