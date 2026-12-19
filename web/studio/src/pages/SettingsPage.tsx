import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, KeyRound, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { copyText } from "@/lib/workspace";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const SCOPES = [
  { id: "workspace:read", label: "workspace:read", description: "读取工作空间基本信息与资源列表" },
  { id: "schema:read", label: "schema:read", description: "读取数据库表与字段结构" },
  { id: "draft:read", label: "draft:read", description: "读取 YAML 草稿与导出内容" },
  { id: "draft:preview", label: "draft:preview", description: "预览 YAML 变更" },
  { id: "draft:write", label: "draft:write", description: "保存 YAML 草稿" },
  { id: "tool:debug", label: "tool:debug", description: "在授权数据源上调试工具" },
] as const;

export function SettingsPage({ tenant }: { tenant: string }) {
  const qc = useQueryClient();
  const [name, setName] = useState("coding-agent");
  const [selectedScopes, setSelectedScopes] = useState<string[]>(SCOPES.map((s) => s.id));
  const [revealedToken, setRevealedToken] = useState<string | null>(null);
  const [showToken, setShowToken] = useState(false);

  const keys = useQuery({
    queryKey: ["workspace-api-keys", tenant],
    queryFn: () => api.listWorkspaceAPIKeys(tenant),
    retry: false,
  });

  const createMut = useMutation({
    mutationFn: () => api.createWorkspaceAPIKey(tenant, { name: name.trim(), scopes: selectedScopes }),
    onSuccess: async (res) => {
      setRevealedToken(res.token);
      setShowToken(true);
      await qc.invalidateQueries({ queryKey: ["workspace-api-keys", tenant] });
      toast.success(msg("已创建工作空间 API Key，令牌仅展示一次"));
    },
    onError: (err: Error) => toast.error(err.message),
  });

  const revokeMut = useMutation({
    mutationFn: (id: string) => api.revokeWorkspaceAPIKey(tenant, id),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: ["workspace-api-keys", tenant] });
      toast.success(msg("已撤销 API Key"));
    },
    onError: (err: Error) => toast.error(err.message),
  });

  const toggleScope = (scope: string) => {
    setSelectedScopes((prev) => (prev.includes(scope) ? prev.filter((s) => s !== scope) : [...prev, scope]));
  };

  return (
    <div className="space-y-5">
      <div className="page-heading">
        <div>
          <h1>{msg("设置")}</h1>
          <p className="text-xs text-muted-foreground">
            {msg("管理员密码与 Session 可在右上角管理员菜单中管理；这里管理供 Coding Agent 使用的 Workspace API Key。")}
          </p>
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <KeyRound className="size-4" />
            {msg("Workspace API Keys")}
          </CardTitle>
          <CardDescription>
            {msg("每个 Key 仅属于当前工作空间，可调用受限 REST API 读取 Schema、预览和保存草稿；不能发布、删除或修改数据源凭据。")}
          </CardDescription>
        </CardHeader>
        <CardContent className="settings-content space-y-4">
          <div className="space-y-3 rounded-lg border p-3">
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-[180px] flex-1 space-y-1.5">
                <Label htmlFor="api-key-name" className="text-xs">{msg("名称")}</Label>
                <Input
                  id="api-key-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="coding-agent"
                  className="h-8 text-xs"
                />
              </div>
              <Button
                size="sm"
                className="h-8"
                disabled={!name.trim() || selectedScopes.length === 0 || createMut.isPending}
                onClick={() => createMut.mutate()}
              >
                <Plus className="size-3.5" />
                {createMut.isPending ? msg("创建中...") : msg("生成 API Key")}
              </Button>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              {SCOPES.map((scope) => (
                <label key={scope.id} className="flex cursor-pointer items-start gap-2 rounded-md border px-2.5 py-2 text-xs">
                  <Checkbox
                    checked={selectedScopes.includes(scope.id)}
                    onCheckedChange={() => toggleScope(scope.id)}
                  />
                  <span className="space-y-0.5">
                    <code className="block font-mono text-2xs">{scope.label}</code>
                    <span className="block text-2xs text-muted-foreground">{msg(scope.description)}</span>
                  </span>
                </label>
              ))}
            </div>
          </div>

          {revealedToken && (
            <Alert>
              <AlertDescription className="space-y-2 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium">{msg("API Key 已生成，仅展示一次，请立即保存：")}</span>
                  <div className="flex gap-1.5">
                    <Button size="xs" variant="outline" onClick={() => setShowToken((v) => !v)}>
                      {showToken ? msg("隐藏令牌") : msg("显示令牌")}
                    </Button>
                    <Button size="xs" variant="outline" onClick={() => copyText(revealedToken)}>
                      <Copy className="size-3" />
                      {msg("复制")}
                    </Button>
                  </div>
                </div>
                <code className="block break-all rounded bg-muted px-2 py-1.5 font-mono text-2xs">
                  {showToken ? revealedToken : "••••••••••••••••••••••••"}
                </code>
                <div className="text-2xs text-muted-foreground">
                  {msg("请求时使用 Authorization: Bearer <API Key>；管理员发布仍由人工完成。")}
                </div>
              </AlertDescription>
            </Alert>
          )}

          {keys.isError ? (
            <p className="text-xs text-destructive">{keys.error.message}</p>
          ) : keys.data?.length ? (
            <div className="divide-y rounded-lg border text-xs">
              {keys.data.map((key) => (
                <div key={key.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{key.name}</span>
                      <code className="font-mono text-2xs text-muted-foreground">{key.tokenPrefix}…</code>
                      {key.revokedAt && <Badge variant="outline" className="text-2xs">{msg("已撤销")}</Badge>}
                    </div>
                    <div className="flex flex-wrap gap-1">
                      {key.scopes.map((scope) => (
                        <Badge key={scope} variant="secondary" className="text-2xs font-mono">{scope}</Badge>
                      ))}
                    </div>
                    <div className="text-2xs text-muted-foreground">
                      {msg("创建于 {0}", new Date(key.createdAt).toLocaleString())}
                      {key.lastUsedAt ? ` · ${msg("最近使用：{0}", new Date(key.lastUsedAt).toLocaleString())}` : ""}
                    </div>
                  </div>
                  {!key.revokedAt && (
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      title={msg("撤销 API Key")}
                      disabled={revokeMut.isPending}
                      onClick={() => revokeMut.mutate(key.id)}
                    >
                      <Trash2 className="size-3.5 text-destructive" />
                    </Button>
                  )}
                </div>
              ))}
            </div>
          ) : (
            <p className="text-2xs text-muted-foreground">{msg("还没有 Workspace API Key。")}</p>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
