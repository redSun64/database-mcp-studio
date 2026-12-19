import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bot, Copy, KeyRound, PlugZap, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { api } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { copyText } from "@/lib/workspace";

export function AiGuidePage({ tenant }: { tenant: string }) {
  const qc = useQueryClient();
  const origin = window.location.origin;
  const mcpUrl = `${origin}/management/mcp/${tenant}`;

  const [keyName, setKeyName] = useState("coding-agent");
  const [testSource, setTestSource] = useState("");
  const [revealedToken, setRevealedToken] = useState<string | null>(null);
  const [showToken, setShowToken] = useState(false);

  const keys = useQuery({
    queryKey: ["agents", tenant],
    queryFn: () => api.agents(tenant),
    retry: false,
  });
  const sources = useQuery({
    queryKey: ["sources", tenant],
    queryFn: () => api.listSources(tenant),
  });

  const issueKey = useMutation({
    mutationFn: () => api.issueAgent(tenant, keyName.trim() || "coding-agent", testSource),
    onSuccess: async (res) => {
      setRevealedToken(res.token);
      setShowToken(false);
      await qc.invalidateQueries({ queryKey: ["agents", tenant] });
      toast.success(msg("已生成 Agent Key，令牌仅展示一次"));
    },
    onError: (err: Error) => toast.error(err.message),
  });

  const revokeKey = useMutation({
    mutationFn: (id: string) => api.revokeAgent(tenant, id),
    onSuccess: async () => {
      setRevealedToken(null);
      await qc.invalidateQueries({ queryKey: ["agents", tenant] });
      toast.success(msg("已吊销 Agent Key"));
    },
    onError: (err: Error) => toast.error(err.message),
  });

  const dbSources = useMemo(
    () => (sources.data ?? []).filter((s) => ["mysql", "postgres", "sqlite"].includes(s.type)),
    [sources.data],
  );

  const tokenValue = revealedToken ?? "${STUDIO_AGENT_TOKEN}";
  const mcpConfig = useMemo(
    () =>
      JSON.stringify(
        {
          mcpServers: {
            "database-mcp-studio": {
              type: "http",
              url: mcpUrl,
              headers: { Authorization: `Bearer ${tokenValue}` },
            },
          },
        },
        null,
        2,
      ),
    [mcpUrl, tokenValue],
  );


  const prompt = msg("请阅读当前项目的业务代码和数据库模型，通过 database-mcp-studio 的 get_reference 和 get_workspace 核对工作空间 {0}，结合 get_schema 将常用查询做成参数化只读工具，用 validate_yaml 校验后通过 update_yaml 合并为新草稿，保留已有工具并汇报待确认项。", tenant);
  const [client, setClient] = useState("json");
  const config = client === "codex"
    ? '[mcp_servers.database-mcp-studio]\nurl = "' + mcpUrl + '"\nbearer_token_env_var = "STUDIO_AGENT_TOKEN"'
    : mcpConfig;
  const display = revealedToken && !showToken ? config.replace(revealedToken, "••••••••") : config;

  return (
    <section className="space-y-5">
      <div className="page-heading"><h1>{msg("连接 Agent")}</h1></div>
      <div className="agent-layout">
        <Card className="agent-config">
          <CardHeader>
            <CardTitle className="flex items-center gap-2"><PlugZap className="size-5 text-primary" />{msg("配置 MCP")}</CardTitle>
            <CardDescription>{msg("在客户端中添加此配置，连接工作空间 {0}。", tenant)}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="agent-url">{msg("当前工作区 MCP 地址")}</Label>
              <div className="flex items-center gap-2">
                <Input id="agent-url" className="min-w-0 font-mono text-xs" readOnly value={mcpUrl} />
                <Button variant="outline" size="icon" aria-label={msg("复制")} onClick={() => copyText(mcpUrl)}><Copy /></Button>
              </div>
            </div>
            <div className="overflow-hidden rounded-lg border">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/40 p-2">
                <Select value={client} onValueChange={setClient}>
                  <SelectTrigger aria-label={msg("客户端")}><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="json">MCP JSON</SelectItem>
                    <SelectItem value="codex">Codex · config.toml</SelectItem>
                  </SelectContent>
                </Select>
                <Button size="sm" onClick={() => copyText(config)}><Copy />{msg("复制配置")}</Button>
              </div>
              <pre className="overflow-x-auto p-4 text-xs leading-6">{display}</pre>
            </div>
            <p className="break-words text-sm text-muted-foreground">
              {client === "json" && revealedToken ? msg("配置含一次性显示的令牌，请保存在客户端私有设置中。") : msg("将工作空间令牌设为客户端环境变量 STUDIO_AGENT_TOKEN。")}
            </p>
            {client === "json" && revealedToken && <Button size="sm" variant="ghost" onClick={() => setShowToken(!showToken)}>{showToken ? msg("隐藏令牌") : msg("显示令牌")}</Button>}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2"><KeyRound className="size-5 text-primary" />{msg("令牌管理与调试权限")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-[160px] flex-1 space-y-1.5">
                <Label htmlFor="agent-key-name" className="text-xs">{msg("凭据名称")}</Label>
                <Input
                  id="agent-key-name"
                  value={keyName}
                  onChange={(e) => setKeyName(e.target.value)}
                  placeholder="coding-agent"
                  className="h-8 text-xs"
                />
              </div>
              <div className="min-w-[160px] flex-1 space-y-1.5">
                <Label htmlFor="agent-test-source" className="text-xs">{msg("允许调试的数据源")}</Label>
                <Select value={testSource || "__none__"} onValueChange={(v) => setTestSource(v === "__none__" ? "" : v)}>
                  <SelectTrigger id="agent-test-source" className="h-8 w-full text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__none__">{msg("不允许调试")}</SelectItem>
                    {dbSources.map((src) => (
                      <SelectItem key={src.id} value={src.name}>
                        {src.name} ({src.type})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <Button disabled={issueKey.isPending || !keyName.trim()} onClick={() => issueKey.mutate()}>
                <KeyRound />{issueKey.isPending ? msg("生成中…") : msg("生成令牌")}
              </Button>
            </div>
            {revealedToken && (
              <Button variant="outline" size="sm" onClick={() => copyText(revealedToken)}><Copy />{msg("复制令牌")}</Button>
            )}
            {keys.isError ? (
              <p className="text-xs text-destructive">{keys.error.message}</p>
            ) : keys.data?.length ? (
              <div className="divide-y rounded-md border text-xs">
                {keys.data.map((key) => (
                  <div key={key.id} className="flex items-center justify-between gap-2 px-2.5 py-1.5">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="truncate font-medium">{key.name}</span>
                      <span className="truncate font-mono text-2xs text-muted-foreground">
                        {key.testSource || msg("不允许执行")}
                      </span>
                    </div>
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      aria-label={msg("吊销 Agent Key")}
                      title={msg("吊销 Agent Key")}
                      disabled={revokeKey.isPending}
                      onClick={() => revokeKey.mutate(key.id)}
                    >
                      <Trash2 className="size-3.5 text-destructive" />
                    </Button>
                  </div>
                ))}
              </div>
            ) : (
              <p className="text-2xs text-muted-foreground">{msg("还没有 Agent Key。生成后令牌只展示一次。")}</p>
            )}

          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2"><Bot className="size-5 text-primary" />{msg("在项目中发给 Agent")}</CardTitle>
            <CardDescription>{msg("在业务项目目录中发送这句话，生成的工具会进入草稿，由你审核并发布。")}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <p className="rounded-lg bg-muted/60 p-4 text-sm leading-7">{prompt}</p>
            <Button onClick={() => copyText(prompt)}><Copy />{msg("复制指令")}</Button>
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
