import { useMemo, useState } from "react";
import { BookOpen, Bot, Copy, FileText, Terminal } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { getAdminToken } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { copyText } from "@/lib/workspace";

export function ManagementMcpPage({ tenant }: { tenant: string }) {
  const [tab, setTab] = useState<"source" | "tool" | "debug" | "app" | "endpoint">("source");
  const origin = window.location.origin;
  const baseUrl = `${origin}/api/v1/tenants/${tenant}`;
  const agentGuideUrl = `${baseUrl}/agent-guide`;
  const hasAdminToken = !!getAdminToken();
  const authHeader = hasAdminToken ? ` \\\n  -H "Authorization: Bearer <TOOLBOX_STUDIO_ADMIN_TOKEN>"` : "";

  const sourceExample = useMemo(
    () => `# 1. 探测已有数据源的表与字段结构
curl "${baseUrl}/sources/sales_db/schema"${hasAdminToken ? ` \\\n  -H "Authorization: Bearer <TOOLBOX_STUDIO_ADMIN_TOKEN>"` : ""}

# 2. 新建或更新数据源（以 MySQL 为例，先调用 POST /sources/test 验证连通性）
curl -X POST "${baseUrl}/sources" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{
    "name": "orders_mysql",
    "type": "mysql",
    "config": {
      "host": "127.0.0.1",
      "port": "3306",
      "database": "analytics",
      "user": "readonly_user",
      "password": "secret"
    },
    "enabled": true
  }'

# 3. 测试已保存数据源连通性
curl -X POST "${baseUrl}/sources/orders_mysql/test"${hasAdminToken ? ` \\\n  -H "Authorization: Bearer <TOOLBOX_STUDIO_ADMIN_TOKEN>"` : ""}`,
    [baseUrl, authHeader, hasAdminToken],
  );

  const createToolExample = useMemo(
    () => `curl -X POST "${baseUrl}/tools" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{
    "name": "orders_summary",
    "type": "sqlite-sql",
    "sourceName": "sales_db",
    "description": "按分类统计订单数与销售额；可选按维度动态聚合。",
    "uiResourceName": "sales_dashboard",
    "config": {
      "statement": "SELECT {{ .dimension }} AS dim, COUNT(*) AS order_count, SUM(amount) AS total_amount FROM orders WHERE category = ?1 GROUP BY {{ .dimension }} LIMIT ?2",
      "parameters": [
        { "name": "category", "type": "string", "description": "商品分类名称" },
        { "name": "limit", "type": "integer", "description": "最大返回行数", "default": 20 }
      ],
      "templateParameters": [
        {
          "name": "dimension",
          "type": "string",
          "description": "聚合维度列名（由 SQL 中 {{ .dimension }} 自动识别）",
          "default": "category",
          "allowedValues": ["category", "customer"]
        }
      ]
    },
    "enabled": true
  }'`,
    [baseUrl, authHeader],
  );

  const debugToolExample = useMemo(
    () => `curl -X POST "${baseUrl}/tools/debug" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{
    "name": "orders_summary",
    "type": "sqlite-sql",
    "sourceName": "sales_db",
    "config": {
      "statement": "SELECT id, customer, amount FROM orders WHERE category = ?1 LIMIT ?2",
      "parameters": [
        { "name": "category", "type": "string", "description": "商品分类名称" },
        { "name": "limit", "type": "integer", "description": "最大返回行数" }
      ]
    },
    "arguments": { "category": "Electronics", "limit": 10 }
  }'`,
    [baseUrl, authHeader],
  );

  const appExample = useMemo(
    () => `# 方式 A（推荐给 Agent）：直接通过 JSON 创建或更新自包含 HTML MCP-App，无需维护本地文件路径
curl -X POST "${baseUrl}/apps" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{
    "name": "sales_dashboard",
    "type": "html",
    "mimeType": "text/html;profile=mcp-app",
    "content": "<!doctype html><html><body><h1>Sales Dashboard</h1></body></html>",
    "enabled": true
  }'

# 方式 B：通过 YAML 草稿批量提交（path 可省略，系统自动预设为 ./ui/<资源名>.html）
REV=$(curl -s "${baseUrl}/draft"${hasAdminToken ? ` -H "Authorization: Bearer <TOKEN>"` : ""} | jq -r .revision)
curl -X POST "${baseUrl}/draft?preview=false" \\${hasAdminToken ? `\n  -H "Authorization: Bearer <TOKEN>" \\` : ""}
  -F "baseRevision=$REV" \\
  -F "mode=merge" \\
  -F "files=@sales_dashboard.html" \\
  -F 'yaml=kind: resource
name: sales_dashboard
type: file
ui: true
---
kind: tool
name: orders_summary
type: sqlite-sql
source: sales_db
description: Aggregate sales
ui:
  resource: sales_dashboard
statement: SELECT category, SUM(amount) AS total FROM orders GROUP BY category'`,
    [baseUrl, authHeader, hasAdminToken],
  );

  const endpointExample = useMemo(
    () => `# 1. 创建或更新 MCP 端点并绑定工具与 MCP-App 资源
curl -X POST "${baseUrl}/endpoints" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{
    "slug": "analytics",
    "name": "Analytics MCP",
    "description": "面向销售分析的只读查询与可视化看板端点",
    "toolNames": ["orders_summary"],
    "appNames": ["sales_dashboard"],
    "authMode": "public",
    "enabled": true
  }'

# 2. 若 authMode 为 "token"，为该端点签发访问凭据
curl -X POST "${baseUrl}/endpoints/analytics/tokens" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{ "name": "coding-agent-key" }'

# 3. 校验全部元数据并热发布上线（MCP 地址：${origin}/mcp/${tenant}/analytics）
curl -X POST "${baseUrl}/publish" \\
  -H "Content-Type: application/json"${authHeader} \\
  -d '{ "message": "publish analytics tools" }'`,
    [baseUrl, authHeader, origin, tenant],
  );

  const agentPrompt = useMemo(
    () => `请先读取 Studio 实时 API 文档：
curl -s "${agentGuideUrl}"${hasAdminToken ? ` -H "Authorization: Bearer $TOOLBOX_STUDIO_ADMIN_TOKEN"` : ""}

然后按文档使用 ${baseUrl} 下的 REST API：
1. 查看数据源列表与实时表结构（GET /sources、GET /sources/{name}/schema）；
2. 根据需求创建参数化工具（POST /tools）并用 POST /tools/debug 验证真实查询输出；
3. 如有需要通过 POST /apps 创建自包含 HTML 交互页面并通过 uiResourceName 绑定；
4. 更新端点（POST /endpoints）并在确认后发布（POST /publish）。`,
    [agentGuideUrl, baseUrl, hasAdminToken],
  );

  const fullMarkdownDoc = useMemo(
    () => `# Database MCP Studio — REST API 使用文档（人机协同）

- **Studio 地址**: \`${origin}\`
- **工作区 (Tenant)**: \`${tenant}\`
- **工作区 API 前缀**: \`${baseUrl}\`
- **实时 Markdown 文档接口**: \`GET ${agentGuideUrl}\`
- **鉴权方式**: ${hasAdminToken ? "携带请求头 `Authorization: Bearer <TOOLBOX_STUDIO_ADMIN_TOKEN>`" : "当前本地实例免鉴权（如服务端配置了 TOOLBOX_STUDIO_ADMIN_TOKEN，则需携带 Bearer Token）。"}

## 标准操作闭环

1. **查看 Schema 与数据源**：\`GET ${origin}/api/v1/meta/schemas\`、\`GET ${baseUrl}/sources\`、\`GET ${baseUrl}/sources/{name}/schema\`
2. **（可选）创建并测通数据源**：\`POST ${baseUrl}/sources\` → \`POST ${baseUrl}/sources/{name}/test\`
3. **创建或更新工具**：\`POST ${baseUrl}/tools\`（支持 \`parameters\` 位置/命名参数，以及由 SQL \`{{ .var }}\` 自动识别的 \`templateParameters\`）
4. **未发布前实时调试**：\`POST ${baseUrl}/tools/debug\`
5. **创建 MCP-App 页面**：推荐直接 \`POST ${baseUrl}/apps\` 提交 JSON（\`type: "html"\`, \`content: "..."\`），无需文件路径；工具绑定设置 \`uiResourceName\` 或在 YAML 中声明 \`ui.resource\`
6. **编排端点并发布**：\`POST ${baseUrl}/endpoints\` → \`POST ${baseUrl}/publish\`

## 1. 数据源管理与表结构探查

\`\`\`bash
${sourceExample}
\`\`\`

## 2. 创建工具（含模板参数与 MCP-App 绑定）

\`\`\`bash
${createToolExample}
\`\`\`

## 3. 实时调试工具

\`\`\`bash
${debugToolExample}
\`\`\`

## 4. 上传 MCP-App 资源与 YAML 草稿

\`\`\`bash
${appExample}
\`\`\`

## 5. 创建端点、签发 Token 与热发布

\`\`\`bash
${endpointExample}
\`\`\`
`,
    [
      origin,
      tenant,
      baseUrl,
      agentGuideUrl,
      hasAdminToken,
      sourceExample,
      createToolExample,
      debugToolExample,
      appExample,
      endpointExample,
    ],
  );

  const workflowSteps = [
    { step: "01", title: msg("探索表结构"), desc: msg("查询 schemas、列出数据源并读取真实表/列") },
    { step: "02", title: msg("创建数据源/工具"), desc: msg("POST 创建数据源与参数化 SQL 工具") },
    { step: "03", title: msg("实时调试 SQL"), desc: msg("调用 tools/debug 验证真实行数据与入参") },
    { step: "04", title: msg("上传 MCP-App"), desc: msg("POST /apps 直接提交自包含 HTML") },
    { step: "05", title: msg("编排 MCP 端点"), desc: msg("绑定工具、App 与公开/Token 鉴权模式") },
    { step: "06", title: msg("热发布上线"), desc: msg("调用 publish 校验并生效至 /mcp 端点") },
  ];

  const endpoints = [
    { method: "GET", path: `/api/v1/tenants/${tenant}/agent-guide`, desc: msg("直接返回面向 Agent 的实时 Markdown 使用文档（含当前数据源清单）") },
    { method: "GET", path: "/api/v1/meta/schemas", desc: msg("查询支持的数据源、工具类型及字段 Schema") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/sources`, desc: msg("列出当前工作区数据源（敏感字段已脱敏）") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/sources`, desc: msg("创建或更新数据源连接配置") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/sources/{name}/test`, desc: msg("测试已保存数据源连通性与延迟") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/sources/{name}/schema`, desc: msg("读取数据库表、视图与字段结构") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/tools`, desc: msg("列出已有自定义工具配置") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/tools`, desc: msg("创建或更新工具（SQL、入参、模板参数、uiResourceName）") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/tools/debug`, desc: msg("直接试运行工具并返回真实查询结果") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/apps`, desc: msg("列出已有 MCP-App 交互界面资源") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/apps`, desc: msg("通过 JSON 直接创建或更新 HTML MCP-App（无需文件路径）") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/endpoints`, desc: msg("列出当前 MCP 端点与工具/App 绑定关系") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/endpoints`, desc: msg("创建或更新 MCP 端点及授权工具列表") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/endpoints/{slug}/tokens`, desc: msg("为 Token 鉴权端点签发访问凭据") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/draft`, desc: msg("获取完整 tools.yaml 草稿与 revision") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/draft?preview=false`, desc: msg("校验并合并/替换 YAML（resource.path 可省略，自动预设 ./ui/<name>.html）") },
    { method: "POST", path: `/api/v1/tenants/${tenant}/publish`, desc: msg("校验全量配置并热发布至 /mcp/{tenant}/{slug}") },
    { method: "GET", path: `/api/v1/tenants/${tenant}/deployments`, desc: msg("查看历史发布记录与版本快照") },
  ];

  const examplePayload = {
    source: sourceExample,
    tool: createToolExample,
    debug: debugToolExample,
    app: appExample,
    endpoint: endpointExample,
  }[tab];

  return (
    <section className="max-w-5xl space-y-5">
      <div className="page-heading">
        <div>
          <h1>{msg("API 使用文档")}</h1>
          <p className="text-xs text-muted-foreground">
            {msg("面向开发者与 Coding Agent（Claude Code / Codex / Cursor）的 REST API 文档：探索表结构、创建并调试工具、上传 MCP-App 及发布端点。")}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => copyText(agentPrompt)}>
            <Bot className="size-3.5" />
            {msg("复制 Agent 接入提示词")}
          </Button>
          <Button onClick={() => copyText(fullMarkdownDoc)}>
            <Copy className="size-3.5" />
            {msg("复制完整 Agent 文档 (Markdown)")}
          </Button>
        </div>
      </div>

      <Alert>
        <BookOpen className="size-4" />
        <AlertDescription className="flex flex-col gap-2 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span>
              {msg("当前工作区 API 前缀：")}
              <code className="ml-1 rounded bg-muted px-1.5 py-0.5 font-mono">{baseUrl}</code>
            </span>
            <Badge variant="secondary" className="text-2xs">
              {hasAdminToken ? msg("需携带 Bearer Admin Token") : msg("本地免鉴权可用")}
            </Badge>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-2">
            <span className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
              <FileText className="size-3.5 text-foreground" />
              {msg("Agent 可直接拉取实时 Markdown 文档：")}
              <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-foreground">{agentGuideUrl}</code>
            </span>
            <Button size="xs" variant="ghost" onClick={() => copyText(`curl -s "${agentGuideUrl}"`)}>
              <Copy className="size-3" />
              {msg("复制 curl")}
            </Button>
          </div>
        </AlertDescription>
      </Alert>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 lg:grid-cols-6">
        {workflowSteps.map((item) => (
          <Card key={item.step} className="gap-1.5 p-3">
            <div className="font-mono text-2xs font-semibold text-primary">STEP {item.step}</div>
            <div className="text-xs font-semibold text-foreground">{item.title}</div>
            <p className="text-2xs leading-relaxed text-muted-foreground">{item.desc}</p>
          </Card>
        ))}
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{msg("REST API 端点速查")}</CardTitle>
          <CardDescription>
            {msg("所有元数据创建与修改均先落入当前工作区草稿，调用 POST /publish 后热更新至线上 MCP 服务。")}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="overflow-hidden rounded-lg border">
            <Table>
              <TableHeader>
                <TableRow className="bg-muted/40">
                  <TableHead className="w-20 text-xs">{msg("方法")}</TableHead>
                  <TableHead className="text-xs">{msg("路径")}</TableHead>
                  <TableHead className="text-xs">{msg("用途说明")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {endpoints.map((ep) => (
                  <TableRow key={ep.method + ep.path}>
                    <TableCell>
                      <Badge variant={ep.method === "GET" ? "secondary" : "default"} className="font-mono text-3xs">
                        {ep.method}
                      </Badge>
                    </TableCell>
                    <TableCell className="font-mono text-xs">{ep.path}</TableCell>
                    <TableCell className="text-xs text-muted-foreground">{ep.desc}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <Terminal className="size-4" />
              {msg("Schema 与调用示例")}
            </CardTitle>
            <CardDescription>{msg("覆盖数据源、工具（含模板参数）、调试、MCP-App 与端点发布的完整请求示例。")}</CardDescription>
          </div>
          <Tabs value={tab} onValueChange={(v) => setTab(v as typeof tab)}>
            <TabsList className="h-8 flex-wrap">
              <TabsTrigger value="source" className="text-xs">{msg("数据源")}</TabsTrigger>
              <TabsTrigger value="tool" className="text-xs">{msg("创建工具")}</TabsTrigger>
              <TabsTrigger value="debug" className="text-xs">{msg("调试工具")}</TabsTrigger>
              <TabsTrigger value="app" className="text-xs">MCP-App</TabsTrigger>
              <TabsTrigger value="endpoint" className="text-xs">{msg("端点与发布")}</TabsTrigger>
            </TabsList>
          </Tabs>
        </CardHeader>
        <CardContent>
          <Tabs value={tab}>
            <TabsContent value={tab} className="mt-0 space-y-2">
              <div className="flex justify-end">
                <Button size="xs" variant="outline" onClick={() => copyText(examplePayload)}>
                  <Copy className="size-3" />
                  {msg("复制示例")}
                </Button>
              </div>
              <pre className="overflow-x-auto rounded-lg border bg-muted/40 p-3.5 font-mono text-xs leading-relaxed">
                {examplePayload}
              </pre>
            </TabsContent>
          </Tabs>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{msg("关键 Schema 约定")}</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-3 text-xs text-muted-foreground md:grid-cols-2">
          <div className="rounded-lg border bg-muted/20 p-3">
            <div className="mb-1 font-medium text-foreground">{msg("SQL 参数占位符（按数据库驱动区分）")}</div>
            <p className="leading-relaxed">
              {msg("PostgreSQL 使用 $1, $2；MySQL 使用 ?；SQLite 使用 ?1, ?2（按 parameters 数组顺序绑定）；SQL Server / Spanner 使用 @name。")}
            </p>
          </div>
          <div className="rounded-lg border bg-muted/20 p-3">
            <div className="mb-1 font-medium text-foreground">{msg("SQL 模板参数（{{ .变量 }} 自动识别）")}</div>
            <p className="leading-relaxed">
              {msg("在 statement 中写入 {{ .dimension }} 等 Go 模板表达式时，Studio 会自动识别出对应 templateParameters，支持配置类型、默认值与 allowedValues 枚举白名单。")}
            </p>
          </div>
          <div className="rounded-lg border bg-muted/20 p-3">
            <div className="mb-1 font-medium text-foreground">{msg("MCP-App 资源绑定与路径预设")}</div>
            <p className="leading-relaxed">
              {msg("通过 POST /apps 可直接提交 HTML 内容；若通过 YAML（kind: resource）导入，path 可省略，系统自动预设为 ./ui/<资源名>.html。工具侧使用 uiResourceName（JSON）或 ui.resource（YAML）绑定。")}
            </p>
          </div>
          <div className="rounded-lg border bg-muted/20 p-3">
            <div className="mb-1 font-medium text-foreground">{msg("并发草稿与发布语义")}</div>
            <p className="leading-relaxed">
              {msg("调用 /draft 修改 YAML 时需携带当前 revision（baseRevision）防覆盖冲突；数据源查询返回的密码会脱敏为 ***。所有变更均在调用 POST /publish 后即时生效。")}
            </p>
          </div>
        </CardContent>
      </Card>
    </section>
  );
}
