import { msg, locale, setLocale } from "@/lib/i18n";
import { ConfirmProvider, useConfirm } from "@/components/ConfirmProvider";
import { DirtyContext } from "@/hooks/use-draft";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { QueryClient, QueryClientProvider, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Files,
  BookOpen,
  ArrowLeft,
  Check,
  Search,
  ChevronsUpDown,
  Database,
  Languages,
  Layers,
  FileCode2,
  LayoutDashboard,
  Moon,
  Plus,
  Rocket,
  ScrollText,
  Settings,
  Waypoints,
  Sun,
  Terminal,
  Wrench,
} from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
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
import { AccountMenu } from "@/components/AccountMenu";
import { LoginPage } from "@/pages/LoginPage";
import { WorkspaceSelectPage } from "@/pages/WorkspaceSelectPage";
import { api } from "@/lib/api";
import { isValidSlug } from "@/lib/slug";
import { keyOf, kinds, meta, useWorkspace } from "@/lib/workspace";

const OverviewPage = lazy(() => import("@/pages/OverviewPage").then((m) => ({ default: m.OverviewPage })));
const CatalogPage = lazy(() => import("@/pages/CatalogPage").then((m) => ({ default: m.CatalogPage })));
const YamlPage = lazy(() => import("@/pages/YamlPage"));
const Changes = lazy(() => import("@/components/Changes").then((m) => ({ default: m.Changes })));
const FilesPage = lazy(() => import("@/pages/FilesPage").then((m) => ({ default: m.FilesPage })));
const ConnectionsPage = lazy(() =>
  import("@/pages/ConnectionsPage").then((m) => ({ default: m.ConnectionsPage })),
);
const DeploymentsPage = lazy(() =>
  import("@/pages/DeploymentsPage").then((m) => ({ default: m.DeploymentsPage })),
);
const EndpointsPage = lazy(() => import("@/pages/EndpointsPage").then((m) => ({ default: m.EndpointsPage })));
const LogsPage = lazy(() => import("@/pages/LogsPage").then((m) => ({ default: m.LogsPage })));
const PlaygroundPage = lazy(() => import("@/pages/PlaygroundPage").then((m) => ({ default: m.PlaygroundPage })));
const AiGuidePage = lazy(() =>
  import("@/pages/AiGuidePage").then((m) => ({ default: m.AiGuidePage })),
);
const SettingsPage = lazy(() => import("@/pages/SettingsPage").then((m) => ({ default: m.SettingsPage })));
const ToolsPage = lazy(() => import("@/pages/ToolsPage").then((m) => ({ default: m.ToolsPage })));

const queryClient = new QueryClient();

const PRIMARY_NAV = [
  {
    id: "overview",
    get label() {
      return msg("工作空间总览");
    },
    icon: LayoutDashboard,
  },
  {
    id: "connections",
    get label() {
      return msg("数据源");
    },
    icon: Database,
  },
  {
    id: "tools",
    get label() {
      return msg("工具");
    },
    icon: Wrench,
  },
  {
    id: "apps",
    get label() {
      return msg("MCP-App 资源");
    },
    icon: Files,
  },
  {
    id: "endpoints",
    get label() {
      return msg("MCP 端点");
    },
    icon: Waypoints,
  },
  {
    id: "yaml",
    get label() {
      return msg("配置迁移");
    },
    icon: FileCode2,
  },
] as const;

const OPERATIONS_NAV = [
  {
    id: "deployments",
    get label() {
      return msg("发布记录");
    },
    icon: Rocket,
  },
  {
    id: "logs",
    get label() {
      return msg("调用日志");
    },
    icon: ScrollText,
  },
] as const;

const SYSTEM_NAV = [
  {
    id: "ai-guide",
    get label() {
      return msg("连接 Agent");
    },
    icon: BookOpen,
  },
  {
    id: "settings",
    get label() {
      return msg("设置");
    },
    icon: Settings,
  },
] as const;

const ALL_NAV = [
  ...PRIMARY_NAV,
  ...OPERATIONS_NAV,
  ...SYSTEM_NAV,
  {
    id: "playground",
    get label() {
      return msg("端点调试");
    },
    icon: Terminal,
  },
] as const;

function NavButton({
  item,
  active,
  badge,
  dot,
  go,
}: {
  item: (typeof ALL_NAV)[number];
  active: boolean;
  badge?: number;
  dot?: boolean;
  go: () => void;
}) {
  const { setOpenMobile } = useSidebar();
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        aria-current={active ? "page" : undefined}
        isActive={active}
        tooltip={item.label}
        onClick={() => {
          setOpenMobile(false);
          go();
        }}
      >
        <item.icon />
        <span className="truncate">{item.label}</span>
        {dot && <span className="ml-auto size-2 shrink-0 rounded-full bg-amber-500 group-data-[collapsible=icon]:hidden" />}
        {badge !== undefined && (
          <Badge variant="secondary" className="ml-auto h-4 px-1.5 text-3xs font-medium tabular-nums group-data-[collapsible=icon]:hidden">
            {badge}
          </Badge>
        )}
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

function readTab() {
  const hash = location.hash.slice(1);
  const page = hash.split("/")[0];
  if (page === "coding-agent" || page === "api-docs") return "ai-guide";
  return ALL_NAV.some((item) => item.id === page) ? hash : "overview";
}

function StudioShell() {
  const [language, updateLanguage] = useState(locale);
  const languageLabel = language === "en" ? "简体中文" : "English";
  const qc = useQueryClient();
  const dirty = useRef(false);
  const ask = useConfirm();
  const confirmDiscard = () =>
    ask({
      title: msg("放弃未保存的修改？"),
      description: msg("离开后，本次修改将丢失。取消可返回编辑器继续保存。"),
      action: msg("放弃修改"),
    });
  const [route, updateTab] = useState(readTab);
  const [unauthorized, setUnauthorized] = useState(false);
  const [showSelector, setShowSelector] = useState<boolean>(() => !localStorage.getItem("studio_tenant"));
  const [wsSearch, setWsSearch] = useState("");
  const [tab, resourceId] = route.split("/");
  const kind = kinds.find((k) => k === tab);
  const [searchOpen, setSearchOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [message, setMessage] = useState("");
  async function setTab(page: string, id?: string) {
    const next = id ? page + "/" + id : page;
    if (next !== route && dirty.current && !(await confirmDiscard())) return;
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
        if (!(await confirmDiscard())) return;
        history.replaceState(null, "", "#" + next);
      }
      updateTab(next);
    };
    const jump = (e: KeyboardEvent) => {
      if (
        (e.ctrlKey || e.metaKey) &&
        e.key.toLowerCase() === "k" &&
        !document.querySelector('[role="dialog"],[role="alertdialog"]')
      ) {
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
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [route]);
  const [toolDraftSQL, setToolDraftSQL] = useState<{ sourceName: string; sql: string } | null>(null);
  const [toolsSourceFilter, setToolsSourceFilter] = useState<string>("");
  const [tenantSlug, setTenantSlug] = useState<string>(() => localStorage.getItem("studio_tenant") ?? "");
  const [dark, setDark] = useState<boolean>(() => localStorage.getItem("studio_theme") === "dark");
  const [createOpen, setCreateOpen] = useState(false);
  const [newSlug, setNewSlug] = useState("");
  const [newName, setNewName] = useState("");
  const newSlugValue = newSlug.trim();
  const newSlugError = newSlugValue && !isValidSlug(newSlugValue)
    ? msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。")
    : "";

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    localStorage.setItem("studio_theme", dark ? "dark" : "light");
  }, [dark]);

  const me = useQuery({
    queryKey: ["auth", "me"],
    queryFn: api.me,
    retry: false,
  });
  useEffect(() => {
    const expired = () => {
      setUnauthorized(true);
      setShowSelector(true);
      setTenantSlug("");
      localStorage.removeItem("studio_tenant");
    };
    window.addEventListener("studio:unauthorized", expired);
    return () => window.removeEventListener("studio:unauthorized", expired);
  }, []);
  const tenants = useQuery({
    queryKey: ["workspaces"],
    queryFn: api.listWorkspaces,
    retry: false,
    enabled: me.isSuccess && !unauthorized,
  });

  const space = useWorkspace(tenantSlug, !showSelector && !!tenants.data?.some((t) => t.slug === tenantSlug && t.status === "active"));
  const matches = [
    ...ALL_NAV.map((item) => ({ ...item, resource: "", hint: item.id })),
    ...kinds.flatMap((kind) =>
      space.config[kind].map((item) => ({
        id: kind,
        label: keyOf(item),
        resource: item.id,
        hint: meta[kind].name + " " + item.name,
        icon: meta[kind].icon,
      })),
    ),
  ].filter((item) => (item.label + " " + item.hint).toLowerCase().includes(search.trim().toLowerCase()));
  const selected = kind && space.config[kind].find((item) => item.id === resourceId);
  const showEditor = kind && resourceId && (selected || (resourceId === "new" && !space.loading));
  const incompleteApps = space.config.apps.filter((a) => a.enabled && a.type === "html" && !a.content?.trim());
  const incompleteSources = space.config.connections.filter((s) => s.enabled && s.needsConfiguration);
  const [reviewRevision, setReviewRevision] = useState("");
  const review = async () => {
    setReviewRevision("");
    setConfirmOpen(true);
    try {
      const current = await api.draft(tenantSlug);
      await space.refresh();
      setReviewRevision(current.revision);
    } catch (error) {
      toast.error((error as Error).message);
    }
  };

  useEffect(() => {
    if (tenants.data?.length === 0 && tenantSlug) setTenantSlug("");
    if (tenants.data && tenants.data.length > 0) {
      const exists = tenants.data.some((t) => t.slug === tenantSlug && t.status === "active");
      if (!tenantSlug || !exists) {
        const first = tenants.data.find((t) => t.status === "active")?.slug ?? "";
        setTenantSlug(first);
        if (first) localStorage.setItem("studio_tenant", first);
      }
    }
  }, [tenants.data, tenantSlug]);

  const clearWorkspaceCache = () => {
    qc.removeQueries({
      predicate: (query) => !["auth", "workspaces"].includes(String(query.queryKey[0])),
    });
  };

  const createTenantMut = useMutation({
    mutationFn: () => {
      const slugValue = newSlug.trim();
      if (!isValidSlug(slugValue)) {
        throw new Error(msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。"));
      }
      if ((tenants.data ?? []).some((t) => t.slug === slugValue)) {
        throw new Error(msg("工作空间标识「{0}」已存在，请使用其他标识。", slugValue));
      }
      return api.createWorkspace({ slug: slugValue, name: newName.trim() || slugValue });
    },
    onSuccess: (created) => {
      setNewSlug("");
      setNewName("");
      setCreateOpen(false);
      qc.setQueryData(["workspaces"], [...(tenants.data ?? []), created]);
      dirty.current = false;
      switchTenant(created.slug);
      setTab("overview");
      qc.invalidateQueries({ queryKey: ["workspaces"] });
      toast.success(msg("已创建工作区「{0}」", created.name));
    },
    onError: (err: Error) => toast.error(msg("创建工作区失败：{0}", err.message)),
  });

  const publishMut = useMutation({
    mutationFn: (slug: string) => api.publish(slug, reviewRevision, message.trim()),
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
    clearWorkspaceCache();
    publishMut.reset();
    setToolDraftSQL(null);
    history.replaceState(null, "", "#overview");
    updateTab("overview");
    setMessage("");
    setTenantSlug(slug);
    localStorage.setItem("studio_tenant", slug);
  };

  const activeTenant = tenants.data?.find((t) => t.slug === tenantSlug);
  const parentKind = tab === "playground" ? "endpoints" : resourceId ? kind : undefined;
  const latestPublished = space.live;
  const activeEndpoint = tab === "endpoints" ? space.config.endpoints.find((e) => e.id === resourceId) : undefined;

  if (unauthorized || me.isError) {
    return (
      <LoginPage
        onSuccess={() => {
          setUnauthorized(false);
          setShowSelector(true);
          setTenantSlug("");
          localStorage.removeItem("studio_tenant");
          qc.invalidateQueries();
          void me.refetch();
        }}
      />
    );
  }
  if (me.isPending) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-muted/30">
        <p className="text-xs text-muted-foreground">{msg("正在验证登录状态…")}</p>
      </main>
    );
  }
  if (!me.data?.user) {
    return (
      <LoginPage
        onSuccess={() => {
          setUnauthorized(false);
          setShowSelector(true);
          setTenantSlug("");
          localStorage.removeItem("studio_tenant");
          qc.invalidateQueries();
          void me.refetch();
        }}
      />
    );
  }
  if (showSelector) {
    return (
      <WorkspaceSelectPage
        user={me.data.user}
        onLoggedOut={() => {
          qc.clear();
          setUnauthorized(true);
          setTenantSlug("");
          localStorage.removeItem("studio_tenant");
          setShowSelector(true);
        }}
        onEnter={(ws) => {
          clearWorkspaceCache();
          dirty.current = false;
          setTenantSlug(ws.slug);
          localStorage.setItem("studio_tenant", ws.slug);
          history.replaceState(null, "", "#overview");
          updateTab("overview");
          setShowSelector(false);
        }}
      />
    );
  }

  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarHeader>
          <div className="brand">
            <img
              src={new URL("./studio-icon.svg?no-inline", import.meta.url).href}
              alt=""
              width="31"
              height="31"
            />
            <span>
              DataBridge <small>MCP Studio</small>
            </span>
          </div>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="outline"
                size="sm"
                className="workspace-switch"
                title={activeTenant?.name}
                aria-label={msg("切换工作区")}
              >
                <Layers className="size-3.5 shrink-0 text-primary" />
                <span className="truncate font-medium">{activeTenant?.name ?? msg("选择工作区")}</span>
                <ChevronsUpDown className="ml-auto size-3.5 shrink-0 opacity-60" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              className="min-w-60 max-w-[calc(100vw-2rem)] rounded-lg"
              align="start"
              sideOffset={6}
            >
              <DropdownMenuLabel className="text-xs text-muted-foreground">{msg("工作区")}</DropdownMenuLabel>
              <div className="px-2 pb-1.5">
                <Input
                  value={wsSearch}
                  onChange={(e) => setWsSearch(e.target.value)}
                  onKeyDown={(e) => e.stopPropagation()}
                  placeholder={msg("搜索工作区…")}
                  className="h-7 text-xs"
                />
              </div>
              {(tenants.data ?? [])
                .filter((t) => {
                  const q = wsSearch.trim().toLowerCase();
                  return !q || t.name.toLowerCase().includes(q) || t.slug.toLowerCase().includes(q);
                })
                .map((t) => (
                <DropdownMenuItem
                  key={t.id}
                  disabled={t.status !== "active"}
                  onClick={async () => {
                    if (t.slug !== tenantSlug && (!dirty.current || (await confirmDiscard())))
                      switchTenant(t.slug);
                  }}
                  className="justify-between gap-3"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <Check
                      className={`size-3.5 shrink-0 ${t.slug === tenantSlug ? "text-primary opacity-100" : "opacity-0"}`}
                    />
                    <span className="truncate">{t.name}</span>
                    {t.status !== "active" && <Badge variant="outline" className="text-2xs">{msg("已禁用")}</Badge>}
                  </div>
                  <span className="shrink-0 font-mono text-xs text-muted-foreground">@{t.slug}</span>
                </DropdownMenuItem>
              ))}
              <DropdownMenuSeparator />
              <DropdownMenuItem onClick={() => setCreateOpen(true)}>
                <Plus className="size-4" />
                <span>{msg("新建工作区")}</span>
              </DropdownMenuItem>
              <DropdownMenuItem
                onClick={() => {
                  clearWorkspaceCache();
                  setShowSelector(true);
                }}
              >
                <Layers className="size-4" />
                <span>{msg("管理工作空间")}</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </SidebarHeader>

        <SidebarContent>
          {[
            { label: msg("工作区"), items: PRIMARY_NAV },
            { label: msg("运维"), items: OPERATIONS_NAV },
            { label: msg("管理"), items: SYSTEM_NAV },
          ].map((group) => (
            <SidebarGroup key={group.label}>
              <SidebarGroupLabel>{group.label}</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  {group.items.map((item) => {
                    const count =
                      item.id === "connections"
                        ? space.config.connections.length
                        : item.id === "tools"
                          ? space.config.tools.length
                          : item.id === "apps"
                            ? space.config.apps.length
                            : item.id === "endpoints"
                              ? space.config.endpoints.length
                              : undefined;
                    const hasPendingDot =
                      (item.id === "yaml" || item.id === "deployments") &&
                      (space.diff?.changes.length ?? 0) > 0;
                    return (
                      <NavButton
                        key={item.id}
                        item={item}
                        active={(parentKind ?? tab) === item.id}
                        badge={activeTenant ? count : undefined}
                        dot={activeTenant ? hasPendingDot : false}
                        go={() => setTab(item.id)}
                      />
                    );
                  })}
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          ))}
        </SidebarContent>

        <SidebarFooter>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton
                tooltip={languageLabel}
                aria-label={languageLabel}
                onClick={() => {
                  const next = language === "en" ? "zh-CN" : "en";
                  setLocale(next);
                  updateLanguage(next);
                }}
              >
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
          <div className="flex min-w-0 items-center gap-2">
            <SidebarTrigger className="-ml-1" />
            <Separator orientation="vertical" className="mr-1 data-[orientation=vertical]:h-4" />
            {parentKind ? (
              <Button
                variant="ghost"
                size="sm"
                className="min-w-0"
                onClick={() => setTab(parentKind)}
                aria-label={msg("返回{0}", meta[parentKind].name)}
              >
                <ArrowLeft />
                <span className="truncate">{meta[parentKind].name}</span>
              </Button>
            ) : (
              <span className="truncate text-sm font-semibold text-foreground">
                {ALL_NAV.find((n) => n.id === tab)?.label ?? "Toolbox Studio"}
              </span>
            )}
            {activeTenant && (
              <Button variant="ghost" size="sm" aria-label={msg("快速跳转")} onClick={() => setSearchOpen(true)}>
                <Search />
                <span className="hidden xl:inline">{msg("快速跳转")}</span>
                <kbd className="hidden xl:inline">Ctrl K</kbd>
              </Button>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-2">
          {activeTenant && tab !== "deployments" && (
            <>

              <Button
                variant="surface"
                size="fit"
                className="release-status hidden sm:block"
                onClick={() => setTab("deployments")}
              >
                {space.error ? (
                  msg("同步失败")
                ) : space.loading ? (
                  msg("加载中")
                ) : latestPublished ? (
                  <span className="state">
                    {msg("已上线 v")}
                    {latestPublished.version}
                  </span>
                ) : (
                  <span className="state inactive">{msg("尚未发布")}</span>
                )}
              </Button>
              {tab !== "playground" && !(tab === "endpoints" && showEditor) && !!space.diff?.changes.length && (
                <Button
                  size="sm"
                  variant={showEditor ? "outline" : "default"}
                  onClick={review}
                  disabled={publishMut.isPending}
                >
                  <Rocket className="size-3.5" />
                  {publishMut.isPending ? msg("发布中...") : msg("发布上线")} · {space.diff.changes.length}
                </Button>
              )}
            </>
          )}
            <AccountMenu
              user={me.data.user}
              onLoggedOut={() => {
                qc.clear();
                setUnauthorized(true);
                setShowSelector(true);
                setTenantSlug("");
                localStorage.removeItem("studio_tenant");
              }}
              onManageWorkspaces={() => {
                clearWorkspaceCache();
                setShowSelector(true);
              }}
            />
          </div>
        </header>

        <DirtyContext.Provider value={dirty}>
          <div className="workspace" data-page={tab} key={tenantSlug}>
            {tenants.isPending ? (
              <p role="status">{msg("正在载入工作区…")}</p>
            ) : tenants.isError ? (
              <div className="mx-auto mt-16 max-w-md space-y-4 text-center">
                <h1>{msg("无法加载工作区")}</h1>
                <p role="alert" className="text-xs text-destructive">{tenants.error.message}</p>
                <Button variant="outline" onClick={() => tenants.refetch()} disabled={tenants.isFetching}>
                  {msg("重试")}
                </Button>
              </div>
            ) : !activeTenant ? (
              <div className="mx-auto mt-12 max-w-md">
                <Card>
                  <CardHeader>
                    <CardTitle>{msg("创建你的第一个工作区")}</CardTitle>
                    <CardDescription>
                      {msg("每个工作区拥有独立的数据源连接池、自定义工具集、MCP Apps 与多端点访问凭据。")}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4">
                    <div className="space-y-1.5">
                      <Label htmlFor="init-slug">{msg("工作区标识（Slug）")}</Label>
                      <Input
                        id="init-slug"
                        value={newSlug}
                        onChange={(e) => setNewSlug(e.target.value)}
                        placeholder={msg("例如：ecommerce")}
                        className="font-mono"
                        aria-invalid={!!newSlugError || undefined}
                      />
                      {newSlugError ? (
                        <p role="alert" className="text-2xs text-destructive">{newSlugError}</p>
                      ) : (
                        <p className="text-2xs text-muted-foreground">{msg("用于 MCP 访问路径，例如 /mcp/slug/endpoint；仅支持小写字母、数字、下划线或短横线。")}</p>
                      )}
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
              <Suspense key={tab === "tools" && resourceId ? `${tenantSlug}-tools-editor` : route} fallback={<p role="status">{msg("正在载入页面…")}</p>}>
                {tab === "overview" ? (
                  space.error ? (
                    <div className="empty" role="status">
                      {msg("读取资源失败：")}{space.error.message}
                      <Button onClick={space.refresh}>{msg("重试")}</Button>
                    </div>
                  ) : space.loading ? (
                    <p role="status">{msg("正在加载工作区…")}</p>
                  ) : (
                    <OverviewPage tenant={tenantSlug} space={space} go={setTab} />
                  )
                ) : kind && (space.loading || space.error) && !showEditor ? (
                  <div className="empty" role="status">
                    {space.error ? (
                      <>
                        {msg("读取资源失败：")}
                        {space.error.message}
                        <Button onClick={space.refresh}>{msg("重试")}</Button>
                      </>
                    ) : (
                      msg("正在加载工作区…")
                    )}
                  </div>
                ) : tab === "yaml" ? (
                  <YamlPage tenant={tenantSlug} dark={dark} />
                ) : kind && !resourceId ? (
                  <CatalogPage
                    key={kind}
                    space={space}
                    kind={kind}
                    go={setTab}
                    initialField={kind === "tools" ? toolsSourceFilter : undefined}
                    onClearInitialField={() => setToolsSourceFilter("")}
                    onViewSourceTools={(sourceName) => {
                      setToolsSourceFilter(sourceName);
                      void setTab("tools");
                    }}
                  />
                ) : kind && !showEditor ? (
                  <div className="empty">
                    {msg("找不到此资源")}
                    <Button onClick={() => setTab(kind)}>{msg("返回列表")}</Button>
                  </div>
                ) : null}
                {showEditor && tab === "tools" && (
                  <ToolsPage
                    tenant={tenantSlug}
                    dark={dark}
                    item={space.config.tools.find((t) => t.id === resourceId)}
                    isNew={resourceId === "new"}
                    pendingToolNames={new Set((space.diff?.changes ?? []).filter((c) => c.kind === "tools").map((c) => c.name))}
                    initialDraft={toolDraftSQL}
                    onClearInitialDraft={() => setToolDraftSQL(null)}
                    onSelectTool={(id) => void setTab("tools", id || undefined)}
                  />
                )}
                {showEditor && tab === "connections" && (
                  <ConnectionsPage
                    tenant={tenantSlug}
                    item={space.config.connections.find((s) => s.id === resourceId)}
                    onClose={() => void setTab("connections")}
                    onCreateTool={async (sourceName) => {
                      if (dirty.current && !(await confirmDiscard())) return;
                      dirty.current = false;
                      setToolDraftSQL({ sourceName, sql: "" });
                      setTab("tools", "new");
                    }}
                  />
                )}
                {showEditor && tab === "endpoints" && (
                  <EndpointsPage
                    tenant={tenantSlug}
                    item={activeEndpoint}
                    liveEndpoints={space.diff?.liveEndpoints}
                    pending={
                      !!space.diff?.changes.some(
                        (change) => change.kind === "endpoints" && change.name === activeEndpoint?.slug,
                      )
                    }
                    onPublish={review}
                    onTry={(slug) => setTab("playground", slug)}
                  />
                )}
                {tab === "playground" && (
                  <PlaygroundPage
                    tenant={tenantSlug}
                    initialSlug={resourceId ?? ""}
                    liveEndpoints={space.diff?.liveEndpoints}
                    onPublish={review}
                  />
                )}
                {tab === "deployments" && (
                  <DeploymentsPage
                    changes={<Changes space={space} go={setTab} />}
                    tenant={tenantSlug}
                    onPublish={review}
                    publishing={publishMut.isPending}
                  />
                )}
                {showEditor && tab === "apps" && (
                  <FilesPage
                    tenant={tenantSlug}
                    item={space.config.apps.find((a) => a.id === resourceId)}
                    done={() => setTab("apps")}
                    dark={dark}
                  />
                )}
                {tab === "ai-guide" && <AiGuidePage key={tenantSlug} tenant={tenantSlug} />}
                {tab === "logs" && <LogsPage tenant={tenantSlug} />}
                {tab === "settings" && <SettingsPage key={tenantSlug} tenant={tenantSlug} />}
              </Suspense>
            )}
          </div>
        </DirtyContext.Provider>
      </SidebarInset>

      <Dialog
        open={searchOpen}
        onOpenChange={(open) => {
          setSearchOpen(open);
          setSearch("");
        }}
      >
        <DialogContent
          className="sm:max-w-lg"
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || !["ArrowDown", "ArrowUp"].includes(e.key)) return;
            e.preventDefault();
            const entries = [...e.currentTarget.querySelectorAll<HTMLElement>("input,[data-jump]")];
            const index = entries.indexOf(document.activeElement as HTMLElement);
            entries[(index + (e.key === "ArrowDown" ? 1 : -1) + entries.length) % entries.length]?.focus();
          }}
        >
          <DialogHeader>
            <DialogTitle>{msg("快速跳转")}</DialogTitle>
            <DialogDescription>{msg("用 ↑ ↓ 选择，按 Enter 打开，Esc 关闭。")}</DialogDescription>
          </DialogHeader>
          <Input
            autoFocus
            aria-label={msg("搜索资源或页面")}
            placeholder={msg("搜索资源、端点或页面")}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => {
              if (!e.nativeEvent.isComposing && e.key === "Enter" && matches[0])
                setTab(matches[0].id, matches[0].resource);
            }}
          />
          <div className="grid max-h-[50vh] overflow-auto">
            {matches.map((item) => (
              <Button
                data-jump
                key={item.id + item.resource}
                variant="ghost"
                className="min-w-0 justify-start focus-visible:bg-secondary"
                onClick={() => setTab(item.id, item.resource)}
              >
                <item.icon />
                <span className="truncate">{item.label}</span>
                <small className="ml-auto text-muted-foreground">
                  {item.resource ? meta[item.id as keyof typeof meta].name : item.hint}
                </small>
              </Button>
            ))}
            {!matches.length && <p>{msg("没有匹配的页面")}</p>}
          </div>
        </DialogContent>
      </Dialog>
      <Dialog
        open={confirmOpen}
        onOpenChange={(open) => {
          if (!publishMut.isPending) {
            publishMut.reset();
            setConfirmOpen(open);
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("发布工作区「{0}」？", tenantSlug)}</DialogTitle>
            <DialogDescription>
              {msg("所有已保存的变更将一起更新到线上 MCP 服务。未保存的内容不会发布。")}
            </DialogDescription>
          </DialogHeader>
          {dirty.current && (
            <Alert>
              <AlertTriangle className="size-4" />
              <AlertDescription className="text-xs">
                {msg("当前编辑器存在未保存的修改，请先保存后再发布，否则这些改动不会生效。")}
              </AlertDescription>
            </Alert>
          )}
          <Suspense fallback={msg("正在读取变更…")}>
            <Changes space={space} />
          </Suspense>
          {incompleteApps.map((app) => (
            <Button
              key={app.id}
              variant="outline"
              onClick={() => {
                setConfirmOpen(false);
                void setTab("apps", app.id);
              }}
            >
              {msg("补充 HTML：{0}", app.name)}
            </Button>
          ))}
          {incompleteSources.map((source) => (
            <Button
              key={source.id}
              variant="outline"
              onClick={() => {
                setConfirmOpen(false);
                void setTab("connections", source.id);
              }}
            >
              {msg("配置数据源：{0}", source.name)}
            </Button>
          ))}
          {publishMut.isError && (
            <p className="text-sm text-destructive" role="alert">
              {publishMut.error.message}
            </p>
          )}
          <Input
            aria-label={msg("发布说明")}
            placeholder={msg("发布说明（选填）")}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
          />
          <DialogFooter>
            <Button
              variant="outline"
              disabled={publishMut.isPending}
              onClick={() => {
                publishMut.reset();
                setConfirmOpen(false);
              }}
            >
              {msg("取消")}
            </Button>
            <Button
              disabled={
                publishMut.isPending ||
                !activeTenant ||
                !reviewRevision ||
                space.fetching ||
                !space.diff ||
                incompleteApps.length > 0 ||
                incompleteSources.length > 0
              }
              onClick={() => publishMut.mutate(tenantSlug)}
            >
              {publishMut.isPending ? msg("正在发布…") : msg("确认发布")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("新建工作区")}</DialogTitle>
            <DialogDescription>
              {msg("工作区标识将用于 MCP 访问路径（例如")} <code className="font-mono">/mcp/slug/endpoint</code>
              {msg("），仅支持小写字母、数字、下划线或短横线。")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="modal-slug">{msg("工作区标识（Slug）")}</Label>
              <Input
                id="modal-slug"
                value={newSlug}
                onChange={(e) => setNewSlug(e.target.value)}
                placeholder="acme"
                className="font-mono"
                aria-invalid={!!newSlugError || undefined}
              />
              {newSlugError && <p role="alert" className="text-2xs text-destructive">{newSlugError}</p>}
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
              onClick={async () => {
                if (!dirty.current || (await confirmDiscard())) createTenantMut.mutate();
              }}
              disabled={!newSlug.trim() || createTenantMut.isPending}
            >
              {createTenantMut.isPending ? msg("创建中...") : msg("确认创建")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </SidebarProvider>
  );
}

function StudioToaster() {
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  useEffect(() => {
    const sync = () => setDark(document.documentElement.classList.contains("dark"));
    const observer = new MutationObserver(sync);
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    sync();
    return () => observer.disconnect();
  }, []);
  return (
    <Toaster
      theme={dark ? "dark" : "light"}
      richColors
      position="bottom-center"
      visibleToasts={3}
      duration={4000}
      closeButton
    />
  );
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ConfirmProvider>
        <StudioShell />
        <StudioToaster />
      </ConfirmProvider>
    </QueryClientProvider>
  );
}
export default App;
