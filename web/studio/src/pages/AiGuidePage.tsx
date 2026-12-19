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
    <section className="mx-auto max-w-4xl space-y-5">
      <div className="page-heading"><h1>{msg("连接编程助手")}</h1></div>
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2"><PlugZap className="size-5 text-primary" />{msg("配置 MCP")}</CardTitle>
          <CardDescription>{msg("在开发工具中连接工作空间 {0}。已配置过的项目可直接复制下方指令。", tenant)}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <select className="rounded-md border bg-background px-3 py-2 text-sm" aria-label={msg("客户端")} value={client} onChange={e => setClient(e.target.value)}>
              <option value="json">MCP JSON</option>
              <option value="codex">Codex · config.toml</option>
            </select>
            <Button variant="outline" disabled={issueKey.isPending || !keyName.trim()} onClick={() => issueKey.mutate()}>
              <KeyRound />{issueKey.isPending ? msg("生成中…") : msg("生成令牌")}
            </Button>
            <Button onClick={() => copyText(config)}><Copy />{msg("复制配置")}</Button>
          </div>
          <p className="text-xs text-muted-foreground">
            {client === "json" && revealedToken ? msg("配置含一次性显示的令牌，请保存在客户端私有设置中。") : msg("将工作空间令牌设为客户端环境变量 STUDIO_AGENT_TOKEN。")}
          </p>
          {revealedToken && <Button variant="outline" size="sm" onClick={() => copyText(revealedToken)}><Copy />{msg("复制令牌")}</Button>}
          <details className="rounded-lg border px-4 py-3 text-sm">
            <summary className="cursor-pointer">{msg("查看配置与 MCP 地址")}</summary>
            <Button className="mt-3" size="sm" variant="outline" onClick={() => copyText(mcpUrl)}><Copy />{msg("当前工作区 MCP 地址")}</Button>
            {client === "json" && revealedToken && <Button size="sm" variant="ghost" onClick={() => setShowToken(!showToken)}>{showToken ? msg("隐藏令牌") : msg("显示令牌")}</Button>}
            <pre className="mt-3 overflow-auto rounded-md bg-muted p-3 text-xs">{display}</pre>
          </details>
          <details className="space-y-3 text-sm">
            <summary className="cursor-pointer text-muted-foreground">{msg("令牌管理与调试权限")} · {keys.data?.length ?? 0}</summary>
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

            </div>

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

          </details>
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
    </section>
  );
}
