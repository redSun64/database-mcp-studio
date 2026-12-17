import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bot, Check, Copy, KeyRound, PlugZap, ShieldCheck, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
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
      setShowToken(true);
      await qc.invalidateQueries({ queryKey: ["agents", tenant] });
      toast.success(msg("已生成 Agent Key，令牌仅展示一次"));
    },
    onError: (err: Error) => toast.error(err.message),
  });

  const revokeKey = useMutation({
    mutationFn: (id: string) => api.revokeAgent(tenant, id),
    onSuccess: async () => {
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

  const prompt = useMemo(
    () =>
      `请作为 Coding Agent，通过 Management MCP 接入 Database MCP Studio 工作区 ${tenant}。
- MCP URL: ${mcpUrl}
- Authorization: Bearer \${STUDIO_AGENT_TOKEN}（通过环境变量注入，不要写入代码、YAML、仓库或日志）

连接后请按以下流程执行：
1. 先调用 get_reference 读取 AI 开发 Skill 规则，并调用 get_workspace 获取当前工作区、revision、数据源和已有 YAML；
2. 分析业务项目的 README、AGENTS.md、Entity/DTO/Enum/Service/Repository、迁移脚本、Mapper 与数据库 Schema；无法确认的业务规则标记为“待确认”，不得猜测；
3. 用 get_yaml / get_schema 获取实时元数据，设计合理的参数化 SQL Tool；
4. 生成符合 Toolbox 规范的多文档 YAML，确保 Tool 类型、Source 类型和 SQL 占位符匹配；
5. 调用 validate_yaml 校验并检查 changes；处理 revision 冲突后调用 update_yaml 仅保存草稿；
6. 向用户汇报新增/修改对象和待确认项。未经用户明确确认禁止发布、删除、修改数据源凭据或覆盖其他 Agent 的修改。`,
    [mcpUrl, tenant],
  );

  const displayConfig = showToken || !revealedToken ? mcpConfig : mcpConfig.replace(revealedToken, "••••••••••••••••");

  return (
    <section className="max-w-4xl space-y-5">
      <div className="page-heading">
        <div className="min-w-0">
          <h1>
            {msg("AI 开发指南")}
            <small>Management MCP</small>
          </h1>
          <p className="text-xs text-muted-foreground">
            {msg("配置 Management MCP，把提示词交给 Coding Agent，即可读取元数据与 Schema 并保存 Toolbox YAML 草稿。")}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => copyText(mcpConfig)}>
            <Copy className="size-3.5" />
            {msg("复制 mcp.json")}
          </Button>
          <Button onClick={() => copyText(prompt)}>
            <Bot className="size-3.5" />
            {msg("复制接入提示词")}
          </Button>
        </div>
      </div>

      <Alert>
        <ShieldCheck className="size-4" />
        <AlertDescription className="text-xs">
          {msg("Agent 只能校验和保存草稿，不能覆盖已有工具、修改数据源凭据、执行发布或删除。Token 请通过环境变量注入，不要写入仓库或日志。")}
        </AlertDescription>
      </Alert>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <PlugZap className="size-4" />
            {msg("MCP 配置")}
          </CardTitle>
          <CardDescription>{msg("把 mcp.json 添加到 Claude Code / Codex / Cursor 等客户端即可接入当前工作区。")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/25 px-3 py-2">
            <div className="min-w-0">
              <div className="text-2xs text-muted-foreground">{msg("当前工作区 MCP 地址")}</div>
              <code className="mt-0.5 block break-all font-mono text-xs">{mcpUrl}</code>
            </div>
            <Button size="xs" variant="outline" onClick={() => copyText(mcpUrl)}>
              <Copy className="size-3" />
              {msg("复制")}
            </Button>
          </div>

          <div className="space-y-3 rounded-lg border p-3">
            <div className="flex items-center gap-1.5 text-sm font-medium">
              <KeyRound className="size-4" />
              {msg("工作区 Agent Key")}
            </div>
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
              <Button size="sm" className="h-8" disabled={issueKey.isPending || !keyName.trim()} onClick={() => issueKey.mutate()}>
                <KeyRound className="size-3.5" />
                {issueKey.isPending ? msg("生成中…") : msg("生成令牌")}
              </Button>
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

            {revealedToken && (
              <Alert>
                <Check className="size-4" />
                <AlertDescription className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span>{msg("令牌已填入下方 mcp.json，仅展示一次，请及时复制。")}</span>
                  <Button size="xs" variant="outline" onClick={() => setShowToken((v) => !v)}>
                    {showToken ? msg("隐藏令牌") : msg("显示令牌")}
                  </Button>
                </AlertDescription>
              </Alert>
            )}
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label className="text-xs">{msg("管理 MCP 接入配置（JSON）")}</Label>
              <Button size="xs" variant="outline" onClick={() => copyText(mcpConfig)}>
                <Copy className="size-3" />
                {msg("复制 mcp.json")}
              </Button>
            </div>
            <pre className="max-h-64 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs leading-relaxed">
              {displayConfig}
            </pre>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Bot className="size-4" />
            {msg("Agent Coding 提示词")}
          </CardTitle>
          <CardDescription>{msg("直接复制给 Coding Agent，配合上面的 MCP 配置使用。")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex justify-end">
            <Button size="xs" variant="outline" onClick={() => copyText(prompt)}>
              <Copy className="size-3" />
              {msg("复制接入提示词")}
            </Button>
          </div>
          <pre className="max-h-80 overflow-auto whitespace-pre-wrap rounded-lg border bg-muted/30 p-3 font-sans text-xs leading-relaxed">
            {prompt}
          </pre>
        </CardContent>
      </Card>
    </section>
  );
}
