import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Database, Pencil, Plus, Power, PowerOff, Search, ArrowRight, Layers } from "lucide-react";
import { toast } from "sonner";
import { api, type AdminUser } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { isValidSlug } from "@/lib/slug";
import type { Tenant } from "@toolbox-studio/shared";
import { AccountMenu } from "@/components/AccountMenu";
import { useConfirm } from "@/components/ConfirmProvider";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

function countOf(ws: Tenant, kind: "sources" | "tools" | "endpoints") {
  if (ws.counts) return ws.counts[kind];
  if (kind === "sources") return ws.sourceCount ?? 0;
  if (kind === "tools") return ws.toolCount ?? 0;
  return ws.endpointCount ?? 0;
}

export function WorkspaceSelectPage({
  user,
  onEnter,
  onLoggedOut,
}: {
  user: AdminUser;
  onEnter: (workspace: Tenant) => void;
  onLoggedOut: () => void;
}) {
  const qc = useQueryClient();
  const ask = useConfirm();
  const [search, setSearch] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [editItem, setEditItem] = useState<Tenant | null>(null);
  const [slug, setSlug] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [editName, setEditName] = useState("");
  const [editDescription, setEditDescription] = useState("");
  const slugValue = slug.trim();
  const slugError = slugValue && !isValidSlug(slugValue)
    ? msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。")
    : "";

  const workspaces = useQuery({ queryKey: ["workspaces"], queryFn: api.listWorkspaces });
  const invalidate = () => qc.invalidateQueries({ queryKey: ["workspaces"] });

  const createMut = useMutation({
    mutationFn: () => {
      const value = slug.trim();
      if (!isValidSlug(value)) {
        throw new Error(msg("标识仅支持小写字母、数字、下划线和短横线，长度 1-63，且需以字母或数字开头和结尾。"));
      }
      if ((workspaces.data ?? []).some((ws) => ws.slug === value)) {
        throw new Error(msg("工作空间标识「{0}」已存在，请使用其他标识。", value));
      }
      return api.createWorkspace({ slug: value, name: name.trim() || value, description: description.trim() });
    },
    onSuccess: (created) => {
      setCreateOpen(false);
      setSlug("");
      setName("");
      setDescription("");
      invalidate();
      toast.success(msg("已创建工作空间「{0}」", created.name));
    },
    onError: (err: Error) => toast.error(msg("创建工作空间失败：{0}", err.message)),
  });

  const updateMut = useMutation({
    mutationFn: () =>
      editItem
        ? api.updateWorkspace(editItem.slug, { name: editName.trim() || editItem.name, description: editDescription.trim() })
        : Promise.reject(new Error("missing workspace")),
    onSuccess: () => {
      setEditItem(null);
      invalidate();
      toast.success(msg("已更新工作空间"));
    },
    onError: (err: Error) => toast.error(msg("更新工作空间失败：{0}", err.message)),
  });

  const toggleMut = useMutation({
    mutationFn: ({ ws, enable }: { ws: Tenant; enable: boolean }) =>
      enable ? api.enableWorkspace(ws.slug) : api.disableWorkspace(ws.slug),
    onSuccess: (_, vars) => {
      invalidate();
      toast.success(vars.enable ? msg("已恢复工作空间") : msg("已禁用工作空间"));
    },
    onError: (err: Error) => toast.error(msg("操作失败：{0}", err.message)),
  });

  const list = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (workspaces.data ?? []).filter(
      (ws) => !q || ws.name.toLowerCase().includes(q) || ws.slug.toLowerCase().includes(q) || (ws.description ?? "").toLowerCase().includes(q),
    );
  }, [workspaces.data, search]);

  const startEdit = (ws: Tenant) => {
    setEditItem(ws);
    setEditName(ws.name);
    setEditDescription(ws.description ?? "");
  };

  const toggle = async (ws: Tenant) => {
    const enable = ws.status !== "active";
    if (!enable) {
      const ok = await ask({
        title: msg("禁用工作空间「{0}」？", ws.name),
        description: msg("禁用后该工作空间的 MCP 端点将停止服务，管理写操作也会被禁止；数据与发布历史会保留，可随时恢复。"),
        action: msg("禁用"),
      });
      if (!ok) return;
    }
    toggleMut.mutate({ ws, enable });
  };

  return (
    <main className="min-h-screen bg-muted/30">
      <header className="border-b bg-background">
        <div className="mx-auto flex h-14 max-w-6xl items-center justify-between gap-3 px-4">
          <div className="flex items-center gap-2.5">
            <span className="flex size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <Database className="size-4" />
            </span>
            <div className="leading-tight">
              <div className="text-sm font-semibold">Database MCP Studio</div>
              <div className="text-2xs text-muted-foreground">{msg("工作空间选择")}</div>
            </div>
          </div>
          <AccountMenu user={user} onLoggedOut={onLoggedOut} />
        </div>
      </header>

      <div className="mx-auto max-w-6xl space-y-6 px-4 py-8">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">{msg("选择工作空间")}</h1>
            <p className="mt-1 text-xs text-muted-foreground">
              {msg("每个工作空间拥有独立的数据源、工具、MCP-App、端点、YAML 配置与运行时。")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={msg("搜索名称、Slug 或描述")}
                className="h-8 w-56 pl-8 text-xs"
              />
            </div>
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="size-3.5" />
              {msg("新建工作空间")}
            </Button>
          </div>
        </div>

        {workspaces.isError ? (
          <Alert variant="destructive">
            <AlertDescription className="flex items-center justify-between gap-3 text-xs">
              <span>{workspaces.error.message}</span>
              <Button size="xs" variant="outline" onClick={() => workspaces.refetch()}>
                {msg("重试")}
              </Button>
            </AlertDescription>
          </Alert>
        ) : workspaces.isPending ? (
          <p className="text-xs text-muted-foreground">{msg("正在加载工作空间…")}</p>
        ) : (workspaces.data?.length ?? 0) === 0 ? (
          <Card className="mx-auto max-w-lg text-center">
            <CardHeader>
              <div className="mx-auto flex size-10 items-center justify-center rounded-lg bg-muted">
                <Layers className="size-5 text-muted-foreground" />
              </div>
              <CardTitle className="text-base">{msg("创建第一个工作空间")}</CardTitle>
              <CardDescription>{msg("工作空间彼此完全隔离，可分别连接不同的数据库并发布独立的 MCP 端点。")}</CardDescription>
            </CardHeader>
            <CardContent>
              <Button onClick={() => setCreateOpen(true)}>
                <Plus className="size-4" />
                {msg("新建工作空间")}
              </Button>
            </CardContent>
          </Card>
        ) : list.length === 0 ? (
          <p className="rounded-lg border border-dashed p-8 text-center text-xs text-muted-foreground">{msg("没有匹配的工作空间")}</p>
        ) : (
          <div className="grid gap-4 md:grid-cols-2">
            {list.map((ws) => {
              const active = ws.status === "active";
              return (
                <Card key={ws.id} className={active ? "" : "opacity-80"}>
                  <CardHeader className="space-y-2 pb-3">
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0">
                        <CardTitle className="flex flex-wrap items-center gap-2 text-base">
                          <span className="truncate">{ws.name}</span>
                          <Badge variant={active ? "secondary" : "outline"} className="text-2xs">
                            {active ? msg("运行中") : msg("已禁用")}
                          </Badge>
                        </CardTitle>
                        <code className="mt-1 block font-mono text-xs text-muted-foreground">@{ws.slug}</code>
                      </div>
                      <div className="flex shrink-0 gap-1">
                        <Button size="icon-xs" variant="ghost" title={msg("编辑工作空间")} onClick={() => startEdit(ws)}>
                          <Pencil className="size-3.5" />
                        </Button>
                        <Button
                          size="icon-xs"
                          variant="ghost"
                          title={active ? msg("禁用工作空间") : msg("恢复工作空间")}
                          disabled={toggleMut.isPending}
                          onClick={() => toggle(ws)}
                        >
                          {active ? <PowerOff className="size-3.5 text-destructive" /> : <Power className="size-3.5 text-primary" />}
                        </Button>
                      </div>
                    </div>
                    <CardDescription className="min-h-8 text-xs leading-relaxed">
                      {ws.description || msg("暂无描述")}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-3">
                    <div className="grid grid-cols-3 gap-2 text-center">
                      <div className="rounded-md bg-muted/50 px-2 py-1.5">
                        <div className="text-sm font-semibold tabular-nums">{countOf(ws, "sources")}</div>
                        <div className="text-2xs text-muted-foreground">{msg("数据源")}</div>
                      </div>
                      <div className="rounded-md bg-muted/50 px-2 py-1.5">
                        <div className="text-sm font-semibold tabular-nums">{countOf(ws, "tools")}</div>
                        <div className="text-2xs text-muted-foreground">{msg("工具")}</div>
                      </div>
                      <div className="rounded-md bg-muted/50 px-2 py-1.5">
                        <div className="text-sm font-semibold tabular-nums">{countOf(ws, "endpoints")}</div>
                        <div className="text-2xs text-muted-foreground">{msg("MCP 端点")}</div>
                      </div>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-2xs text-muted-foreground">
                      <span>{msg("创建于 {0}", new Date(ws.createdAt).toLocaleDateString())}</span>
                      <Button size="sm" disabled={!active} onClick={() => onEnter(ws)}>
                        {msg("进入工作空间")}
                        <ArrowRight className="size-3.5" />
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              );
            })}
          </div>
        )}
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("新建工作空间")}</DialogTitle>
            <DialogDescription>{msg("每个工作空间的数据、YAML、部署历史与运行时完全隔离，不会继承其他空间的配置或凭据。")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="workspace-slug">{msg("工作空间标识（Slug）")}</Label>
              <Input
                id="workspace-slug"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder="acme"
                className="font-mono"
                aria-invalid={!!slugError || undefined}
              />
              {slugError ? (
                <p role="alert" className="text-2xs text-destructive">{slugError}</p>
              ) : (
                <p className="text-2xs text-muted-foreground">{msg("用于 MCP 访问路径，例如 /mcp/slug/endpoint；仅支持小写字母、数字、下划线或短横线。")}</p>
              )}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="workspace-name">{msg("显示名称")}</Label>
              <Input
                id="workspace-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={msg("例如：电商业务工作空间")}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="workspace-description">{msg("描述")}</Label>
              <Textarea
                id="workspace-description"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder={msg("选填，说明该工作空间的业务用途")}
                rows={3}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              {msg("取消")}
            </Button>
            <Button onClick={() => createMut.mutate()} disabled={!slug.trim() || createMut.isPending}>
              {createMut.isPending ? msg("创建中...") : msg("确认创建")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!editItem} onOpenChange={(open) => !open && setEditItem(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("编辑工作空间")}</DialogTitle>
            <DialogDescription>{msg("修改名称和描述不会影响已有的数据源、工具、端点或部署历史。")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="edit-workspace-name">{msg("显示名称")}</Label>
              <Input id="edit-workspace-name" value={editName} onChange={(e) => setEditName(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="edit-workspace-description">{msg("描述")}</Label>
              <Textarea
                id="edit-workspace-description"
                value={editDescription}
                onChange={(e) => setEditDescription(e.target.value)}
                rows={3}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setEditItem(null)}>
              {msg("取消")}
            </Button>
            <Button onClick={() => updateMut.mutate()} disabled={updateMut.isPending}>
              {updateMut.isPending ? msg("正在保存…") : msg("保存")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </main>
  );
}
