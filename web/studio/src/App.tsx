import { msg, locale, setLocale } from "@/lib/i18n";
import { ConfirmProvider, useConfirm } from "@/components/ConfirmProvider";
import { DirtyContext } from "@/hooks/use-draft";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { QueryClient, QueryClientProvider, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AppWindow,
  Boxes,
  ArrowLeft,
  Check,
  Search,
  ChevronsUpDown,
  Database,
  Languages,
  Layers,
  LayoutDashboard,
  Moon,
  Plus,
  Rocket,
  ScrollText,
  Settings,
  Share2,
  Sun,
  Terminal,
  Wrench,
} from "lucide-react";
import { toast } from "sonner";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  useSidebar,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import { Toaster } from "@/components/ui/sonner";
import { api, setAdminToken } from "@/lib/api";
import { keyOf, kinds, meta, useWorkspace } from "@/lib/workspace";



const CatalogPage = lazy(() => import("@/pages/CatalogPage").then(m => ({ default: m.CatalogPage })));
const OverviewPage = lazy(() => import("@/pages/OverviewPage").then(m => ({ default: m.OverviewPage })));
const Changes = lazy(() => import("@/pages/OverviewPage").then(m => ({ default: m.Changes })));
const AppsPage = lazy(() => import("@/pages/AppsPage").then(m => ({ default: m.AppsPage })));
const ConnectionsPage = lazy(() => import("@/pages/ConnectionsPage").then(m => ({ default: m.ConnectionsPage })));
const DeploymentsPage = lazy(() => import("@/pages/DeploymentsPage").then(m => ({ default: m.DeploymentsPage })));
const EndpointsPage = lazy(() => import("@/pages/EndpointsPage").then(m => ({ default: m.EndpointsPage })));
const LogsPage = lazy(() => import("@/pages/LogsPage").then(m => ({ default: m.LogsPage })));
const PlaygroundPage = lazy(() => import("@/pages/PlaygroundPage").then(m => ({ default: m.PlaygroundPage })));
const SettingsPage = lazy(() => import("@/pages/SettingsPage").then(m => ({ default: m.SettingsPage })));
const ToolsPage = lazy(() => import("@/pages/ToolsPage").then(m => ({ default: m.ToolsPage })));

const queryClient = new QueryClient();

const PRIMARY_NAV = [
  { id: "overview", get label() { return msg("工作台"); }, icon: LayoutDashboard },
  { id: "connections", get label() { return msg("数据源"); }, icon: Database },
  { id: "tools", get label() { return msg("自定义工具"); }, icon: Wrench },
  { id: "apps", label: "MCP Apps", icon: AppWindow },
  { id: "endpoints", get label() { return msg("MCP 端点"); }, icon: Share2 },
  { id: "playground", get label() { return msg("在线调试"); }, icon: Terminal },
  { id: "deployments", get label() { return msg("发布版本"); }, icon: Rocket },
] as const;

const SYSTEM_NAV = [
  { id: "logs", get label() { return msg("日志"); }, icon: ScrollText },
  { id: "settings", get label() { return msg("设置"); }, icon: Settings },
] as const;

const ALL_NAV = [...PRIMARY_NAV, ...SYSTEM_NAV];

function NavButton({ item, active, go }: {
  item: typeof ALL_NAV[number]; active: boolean; go: () => void;
}) {
  const { setOpenMobile } = useSidebar();
  return (
    <SidebarMenuItem>
      <SidebarMenuButton isActive={active} tooltip={item.label} onClick={() => {
        setOpenMobile(false);
        go();
      }}>
        <item.icon /><span>{item.label}</span>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

function readTab() {
  const hash = location.hash.slice(1);
  return ALL_NAV.some(item => item.id === hash.split("/")[0]) ? hash : "overview";
}

function StudioShell() {
  const [language, updateLanguage] = useState(locale);
  const languageLabel = language === "en" ? "简体中文" : "English";
  const qc = useQueryClient();
  const dirty = useRef(false);
  const ask = useConfirm();
  const confirmDiscard = () => ask({ title: msg("放弃未保存的修改？"), description: msg("离开后，本次修改将丢失。取消可返回编辑器继续保存。"), action: msg("放弃修改") });
  const [route, updateTab] = useState(readTab);
  const [tab, resourceId, toolId] = route.split("/");
  const kind = kinds.find(k => k === tab);
  const [searchOpen, setSearchOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [message, setMessage] = useState("");
  async function setTab(page: string, id?: string) {
    const next = id ? page + "/" + id : page;
    if (next !== route && dirty.current && !await confirmDiscard()) return;
    if (next !== "tools/new") setToolDraftSQL(null);
    setSearchOpen(false);
    setSearch("");
    if (location.hash !== "#" + next) history.pushState(null, "", "#" + next);
    updateTab(next);
  }
  useEffect(() => {
    const follow = async () => {
      const next = readTab();
      if (next !== route && dirty.current) {
        history.pushState(null, "", "#" + route);
        if (!await confirmDiscard()) return;
        history.replaceState(null, "", "#" + next);
      }
      updateTab(next);
    };
    const jump = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k" && !document.querySelector('[role="dialog"],[role="alertdialog"]')) {
        e.preventDefault();
        setSearchOpen(true);
      }
    };
    window.addEventListener("popstate", follow);
    window.addEventListener("keydown", jump);
    return () => {
      window.removeEventListener("popstate", follow);
      window.removeEventListener("keydown", jump);
    };
  }, [route]);
  useEffect(() => { window.scrollTo(0, 0); }, [route]);
  const [toolDraftSQL, setToolDraftSQL] = useState<{ sourceName: string; sql: string } | null>(null);
  const [tenantSlug, setTenantSlug] = useState<string>(() => localStorage.getItem("studio_tenant") ?? "");
  const [dark, setDark] = useState<boolean>(() => localStorage.getItem("studio_theme") === "dark");
  const [createOpen, setCreateOpen] = useState(false);
  const [newSlug, setNewSlug] = useState("");
  const [newName, setNewName] = useState("");

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    localStorage.setItem("studio_theme", dark ? "dark" : "light");
  }, [dark]);

  const tenants = useQuery({
    queryKey: ["tenants"],
    queryFn: api.listTenants,
    retry: false,
  });

  const space = useWorkspace(tenantSlug, !!tenants.data?.some(t => t.slug === tenantSlug));
  const matches = [
    ...ALL_NAV.map(item => ({ ...item, resource: "", hint: item.id })),
    ...kinds.flatMap(kind => space.config[kind].map(item => ({
      id: kind, label: keyOf(item), resource: item.id, hint: meta[kind].name + " " + item.name, icon: meta[kind].icon,
    }))),
  ].filter(item => (item.label + " " + item.hint).toLowerCase().includes(search.trim().toLowerCase()));
  const selected = kind && space.config[kind].find(item => item.id === resourceId);
  const showEditor = kind && resourceId && (selected || (resourceId === "new" && !space.loading));
  const review = () => { setConfirmOpen(true); space.refresh(); };

  useEffect(() => {
    if (tenants.data?.length === 0 && tenantSlug) setTenantSlug("");
    if (tenants.data && tenants.data.length > 0) {
      const exists = tenants.data.some((t) => t.slug === tenantSlug);
      if (!tenantSlug || !exists) {
        const first = tenants.data[0].slug;
        setTenantSlug(first);
        localStorage.setItem("studio_tenant", first);
      }
    }
  }, [tenants.data, tenantSlug]);

  const createTenantMut = useMutation({
    mutationFn: () => api.createTenant({ slug: newSlug.trim(), name: newName.trim() || newSlug.trim() }),
    onSuccess: (created) => {
      setNewSlug("");
      setNewName("");
      setCreateOpen(false);
      qc.setQueryData(["tenants"], [...(tenants.data ?? []), created]);
      dirty.current = false;
      switchTenant(created.slug);
      setTab("overview");
      qc.invalidateQueries({ queryKey: ["tenants"] });
      toast.success(msg("已创建租户「{0}」", created.name));
    },
    onError: (err: Error) => toast.error(msg("创建租户失败：{0}", err.message)),
  });

  const publishMut = useMutation({
    mutationFn: (slug: string) => api.publish(slug, message.trim()),
    onSuccess: (dep, slug) => {
      setConfirmOpen(false);
      setMessage("");
      qc.invalidateQueries({ queryKey: ["deployments", slug] });
      qc.invalidateQueries({ queryKey: ["logs", slug] });
      toast.success(msg("发布成功：当前生效版本 v{0}", dep.version));
    },
    onError: (err: Error, slug) => {
      qc.invalidateQueries({ queryKey: ["deployments", slug] });
      toast.error(msg("发布失败（已保留旧版本）：{0}", err.message));
    },
  });

  const switchTenant = (slug: string) => {
    publishMut.reset();
    setToolDraftSQL(null);
    history.replaceState(null, "", "#overview");
    updateTab("overview");
    setMessage("");
    setTenantSlug(slug);
    localStorage.setItem("studio_tenant", slug);
  };

  const activeTenant = tenants.data?.find((t) => t.slug === tenantSlug);
  const currentNav = ALL_NAV.find((n) => n.id === tab);
  const latestPublished = space.live;

  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarHeader>
          <div className="brand"><Boxes size={23} /><span>Database <small>MCP Studio</small></span></div>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="sm" className="workspace-switch" title={activeTenant?.name} aria-label={msg("切换命名空间")}>
                  <Layers className="size-3.5 shrink-0 text-primary" />
                  <span className="truncate font-medium">
                    {activeTenant?.name ?? msg("选择命名空间")}
                  </span>
                  <ChevronsUpDown className="ml-auto size-3.5 shrink-0 opacity-60" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent className="min-w-60 max-w-[calc(100vw-2rem)] rounded-lg" align="start" sideOffset={6}>
                <DropdownMenuLabel className="text-xs text-muted-foreground">
                  {msg("命名空间（租户工作区）")}
                </DropdownMenuLabel>
                {(tenants.data ?? []).map((t) => (
                  <DropdownMenuItem
                    key={t.id}
                    onClick={async () => { if (t.slug !== tenantSlug && (!dirty.current || await confirmDiscard())) switchTenant(t.slug); }}
                    className="justify-between gap-3"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <Check className={`size-3.5 shrink-0 ${t.slug === tenantSlug ? "text-primary opacity-100" : "opacity-0"}`} />
                      <span className="truncate">{t.name}</span>
                    </div>
                    <span className="shrink-0 font-mono text-xs text-muted-foreground">@{t.slug}</span>
                  </DropdownMenuItem>
                ))}
                {(tenants.data?.length ?? 0) > 0 && <DropdownMenuSeparator />}
                <DropdownMenuItem onClick={() => setCreateOpen(true)}>
                  <Plus className="size-4" />
                  <span>{msg("新建命名空间")}</span>
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
        </SidebarHeader>

        <SidebarContent>
          {[
            { label: msg("工作空间"), items: PRIMARY_NAV.slice(0, 4) },
            { label: msg("服务与发布"), items: PRIMARY_NAV.slice(4) },
            { label: msg("管理"), items: SYSTEM_NAV },
          ].map(group => (
            <SidebarGroup key={group.label}>
              <SidebarGroupLabel>{group.label}</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  {group.items.map(item => (
                    <NavButton key={item.id} item={item} active={tab === item.id} go={() => setTab(item.id)} />
                  ))}
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          ))}

        </SidebarContent>

        <SidebarFooter>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton tooltip={languageLabel} aria-label={languageLabel} onClick={() => {
                const next = language === "en" ? "zh-CN" : "en";
                setLocale(next);
                updateLanguage(next);
              }}>
                <Languages />
                <span lang={language === "en" ? "zh-CN" : "en"}>{languageLabel}</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
            <SidebarMenuItem>
              <SidebarMenuButton
                tooltip={dark ? msg("切换浅色模式") : msg("切换深色模式")}
                onClick={() => setDark((d) => !d)}
              >
                {dark ? <Sun /> : <Moon />}
                <span>{dark ? msg("浅色外观") : msg("深色外观")}</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>

      <SidebarInset className="min-w-0">
        <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b px-4">
          <div className="flex items-center gap-2">
            <SidebarTrigger className="-ml-1" />
            <Separator orientation="vertical" className="mr-2 data-[orientation=vertical]:h-4" />
            <Breadcrumb>
              <BreadcrumbList>
                <BreadcrumbItem>
                  <Button variant="surface" size="fit" className="flex items-center gap-2 text-foreground" onClick={() => setTab(tab)}>
                    {resourceId && <ArrowLeft size={15} />}<span className="truncate">{currentNav?.label}</span>
                  </Button>
                </BreadcrumbItem>
                {kind && resourceId && <>
                  <BreadcrumbSeparator className="hidden lg:block" />
                  <BreadcrumbItem className="hidden lg:block">
                    <BreadcrumbPage className="block max-w-32 truncate xl:max-w-48">{selected ? keyOf(selected) : meta[kind].create}</BreadcrumbPage>
                  </BreadcrumbItem>
                </>}
              </BreadcrumbList>
            </Breadcrumb>
          </div>

          <div className="flex items-center gap-2">
            {activeTenant && (
              <>
                <Button variant="ghost" size="sm" aria-label={msg("快速跳转")} onClick={() => setSearchOpen(true)}>
                  <Search /><span className="hidden xl:inline">{msg("快速跳转")}</span><kbd className="hidden xl:inline">Ctrl K</kbd>
                </Button>
                <Button variant="surface" size="fit" className="release-status hidden lg:block" onClick={() => setTab("deployments")}>
                  {space.error ? msg("同步失败") : space.loading ? msg("加载中") : latestPublished ? (
                    <span className="state">{msg("已上线 v")}{latestPublished.version}</span>
                  ) : (
                    <span className="state inactive">{msg("尚未发布")}</span>
                  )}
                </Button>
                <Button
                  size="sm" variant={space.diff?.changes.length ? "default" : "outline"}
                  onClick={review}
                  disabled={publishMut.isPending}
                >
                  <Rocket className="size-3.5" />
                  {publishMut.isPending ? msg("发布中...") : msg("发布命名空间")}{space.diff?.changes.length ? " · " + space.diff.changes.length : ""}
                </Button>

              </>
            )}

          </div>
        </header>

        <DirtyContext.Provider value={dirty}>
        <div className="workspace" key={tenantSlug}>
          {tenants.isPending ? <p role="status">{msg("正在载入工作空间…")}</p> : tenants.isError ? (
            <form className="mx-auto mt-16 max-w-md space-y-4" onSubmit={e => {
              e.preventDefault();
              const value = String(new FormData(e.currentTarget).get("token") ?? "").trim();
              if (value) { setAdminToken(value); qc.clear(); }
              tenants.refetch();
            }}>
              <h1>{msg("无法加载工作空间")}</h1>
              <p role="alert">{tenants.error.message}</p>
              <Input name="token" type="password" aria-label={msg("管理凭据")} placeholder={msg("如需鉴权，输入管理 Token 并保存到此浏览器")} />
              <Button disabled={tenants.isFetching}>{msg("重新连接")}</Button>
            </form>
          ) : !activeTenant ? (
            <div className="mx-auto mt-12 max-w-md">
              <Card>
                <CardHeader>
                  <CardTitle>{msg("创建你的第一个租户空间")}</CardTitle>
                  <CardDescription>
                    {msg("每个租户拥有独立的数据源连接池、自定义工具集、MCP Apps 与多端点访问凭据。")}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="space-y-1.5">
                    <Label htmlFor="init-slug">{msg("租户标识（Slug）")}</Label>
                    <Input
                      id="init-slug"
                      value={newSlug}
                      onChange={(e) => setNewSlug(e.target.value)}
                      placeholder={msg("例如：ecommerce")}
                      className="font-mono"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="init-name">{msg("显示名称")}</Label>
                    <Input
                      id="init-name"
                      value={newName}
                      onChange={(e) => setNewName(e.target.value)}
                      placeholder={msg("例如：电商业务工作区")}
                    />
                  </div>
                  <Button
                    className="w-full"
                    onClick={() => createTenantMut.mutate()}
                    disabled={!newSlug.trim() || createTenantMut.isPending}
                  >
                    {createTenantMut.isPending ? msg("创建中...") : msg("创建并进入工作区")}
                  </Button>
                </CardContent>
              </Card>
            </div>
          ) : (
            <Suspense key={route} fallback={<p role="status">{msg("正在载入页面…")}</p>}>
              {(kind || tab === "overview") && (space.loading || space.error) && !showEditor ? (
                <div className="empty" role="status">{space.error ? <>{msg("读取资源失败：")}{space.error.message}<Button onClick={space.refresh}>{msg("重试")}</Button></> : msg("正在加载工作空间…")}</div>
              ) : tab === "overview" ? (
                <OverviewPage space={space} title={activeTenant.name || tenantSlug} go={setTab} publish={review} />
              ) : kind && !resourceId ? (
                <CatalogPage key={kind} space={space} kind={kind} go={setTab} />
              ) : kind && !showEditor ? (
                <div className="empty">{msg("找不到此资源")}<Button onClick={() => setTab(kind)}>{msg("返回列表")}</Button></div>
              ) : null}
              {showEditor && tab === "connections" && (
                <ConnectionsPage tenant={tenantSlug} item={space.config.connections.find(s => s.id === resourceId)}
                  onCreateToolFromTable={async (sourceName, sql) => {
                    if (dirty.current && !await confirmDiscard()) return;
                    dirty.current = false;
                    setToolDraftSQL({ sourceName, sql });
                    setTab("tools", "new");
                  }} />
              )}
              {showEditor && tab === "tools" && (
                <ToolsPage tenant={tenantSlug} dark={dark} item={space.config.tools.find(t => t.id === resourceId)}
                  onBind={name => {
                    const tool = space.config.tools.find(t => t.name === name);
                    if (tool) setTab("endpoints", "new/" + tool.id);
                    else toast.info(msg("正在同步工具，请稍后再试"));
                  }}
                  initialDraft={toolDraftSQL} onClearInitialDraft={() => setToolDraftSQL(null)} />
              )}
              {showEditor && tab === "endpoints" && <EndpointsPage tenant={tenantSlug}
                initialTool={resourceId === "new" ? space.config.tools.find(t => t.id === toolId)?.name : undefined}
                item={space.config.endpoints.find(e => e.id === resourceId)} onTry={slug => setTab("playground", slug)} />}
              {tab === "playground" && <PlaygroundPage tenant={tenantSlug} initialSlug={resourceId ?? ""} />}
              {tab === "deployments" && <DeploymentsPage changes={<Changes space={space} go={setTab} />} tenant={tenantSlug} onPublish={review} publishing={publishMut.isPending} />}
              {showEditor && tab === "apps" && <AppsPage tenant={tenantSlug} item={space.config.apps.find(a => a.id === resourceId)} dark={dark} />}
              {tab === "logs" && <LogsPage tenant={tenantSlug} />}
              {tab === "settings" && <SettingsPage tenant={tenantSlug} />}
            </Suspense>
          )}
        </div>
        </DirtyContext.Provider>
      </SidebarInset>

      <Dialog open={searchOpen} onOpenChange={open => { setSearchOpen(open); setSearch(""); }}>
        <DialogContent className="sm:max-w-lg" onKeyDown={e => {
          if (e.nativeEvent.isComposing || !["ArrowDown", "ArrowUp"].includes(e.key)) return;
          e.preventDefault();
          const entries = [...e.currentTarget.querySelectorAll<HTMLElement>("input,[data-jump]")];
          const index = entries.indexOf(document.activeElement as HTMLElement);
          entries[(index + (e.key === "ArrowDown" ? 1 : -1) + entries.length) % entries.length]?.focus();
        }}>
          <DialogHeader>
            <DialogTitle>{msg("快速跳转")}</DialogTitle>
            <DialogDescription>{msg("用 ↑ ↓ 选择，按 Enter 打开，Esc 关闭。")}</DialogDescription>
          </DialogHeader>
          <Input autoFocus aria-label={msg("搜索资源或页面")} placeholder={msg("搜索资源、端点或页面")} value={search} onChange={e => setSearch(e.target.value)}
            onKeyDown={e => { if (!e.nativeEvent.isComposing && e.key === "Enter" && matches[0]) setTab(matches[0].id, matches[0].resource); }} />
          <div className="grid max-h-[50vh] overflow-auto">
            {matches.map(item => <Button data-jump key={item.id + item.resource} variant="ghost" className="min-w-0 justify-start focus-visible:bg-secondary" onClick={() => setTab(item.id, item.resource)}>
              <item.icon /><span className="truncate">{item.label}</span><small className="ml-auto text-muted-foreground">{item.resource ? meta[item.id as keyof typeof meta].name : item.hint}</small>
            </Button>)}
            {!matches.length && <p>{msg("没有匹配的页面")}</p>}
          </div>
        </DialogContent>
      </Dialog>
      <Dialog open={confirmOpen} onOpenChange={open => { if (!publishMut.isPending) { publishMut.reset(); setConfirmOpen(open); } }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("发布命名空间「{0}」？", tenantSlug)}</DialogTitle>
            <DialogDescription>{msg("所有已保存的变更将一起更新到线上 MCP 服务。未保存的内容不会发布。")}</DialogDescription>
          </DialogHeader>
          <Suspense fallback={msg("正在读取变更…")}><Changes space={space} /></Suspense>
          {publishMut.isError && <p className="text-sm text-destructive" role="alert">{publishMut.error.message}</p>}
          <Input aria-label={msg("发布说明")} placeholder={msg("发布说明（选填）")} value={message} onChange={e => setMessage(e.target.value)} />
          <DialogFooter>
            <Button variant="outline" disabled={publishMut.isPending} onClick={() => { publishMut.reset(); setConfirmOpen(false); }}>{msg("取消")}</Button>
            <Button disabled={publishMut.isPending || !activeTenant || space.fetching || !space.diff} onClick={() => publishMut.mutate(tenantSlug)}>
              {publishMut.isPending ? msg("正在发布…") : msg("确认发布")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("新建租户空间")}</DialogTitle>
            <DialogDescription>
              {msg("租户标识将用于 MCP 访问路径（例如")} <code className="font-mono">/mcp/slug/endpoint</code>{msg("），仅支持小写字母、数字、下划线或短横线。")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="modal-slug">{msg("租户标识（Slug）")}</Label>
              <Input
                id="modal-slug"
                value={newSlug}
                onChange={(e) => setNewSlug(e.target.value)}
                placeholder="acme"
                className="font-mono"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="modal-name">{msg("显示名称")}</Label>
              <Input
                id="modal-name"
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder={msg("Acme 研发部")}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              {msg("取消")}
            </Button>
            <Button
              onClick={async () => { if (!dirty.current || await confirmDiscard()) createTenantMut.mutate(); }}
              disabled={!newSlug.trim() || createTenantMut.isPending}
            >
              {createTenantMut.isPending ? msg("创建中...") : msg("确认创建")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Toaster theme={dark ? "dark" : "light"} richColors position="bottom-center" visibleToasts={1} duration={2400} />
    </SidebarProvider>
  );
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ConfirmProvider><StudioShell /></ConfirmProvider>
    </QueryClientProvider>
  );
}
export default App;
