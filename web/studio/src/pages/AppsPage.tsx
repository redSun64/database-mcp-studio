import { msg, locale } from "@/lib/i18n";
import { useDraft } from "@/hooks/use-draft";
import { useEffect, useRef, useState } from "react";
import { Editor, Workbench } from "@/components/Workbench";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { AppItem, AppTemplateConfig } from "@toolbox-studio/shared";
import { Eye, Globe, LayoutGrid, Save, Upload } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";

const defaultHtml = () => `<!doctype html>
<html>
  <head>
    <meta charset="utf-8" />
    <style>
      body { font-family: system-ui, sans-serif; margin: 0; padding: 16px; background: #f8fafc; color: #0f172a; }
      .card { background: white; border: 1px solid #e2e8f0; border-radius: 10px; padding: 16px; }
      pre { background: #f1f5f9; padding: 10px; border-radius: 6px; font-size: 12px; overflow: auto; }
    </style>
  </head>
  <body>
    <div class="card">
      <h3 style="margin:0 0 8px">Database MCP Studio App</h3>
      <div id="out"><p>${msg("等待工具返回数据...")}</p></div>
    </div>
    <script>
      window.addEventListener("message", (ev) => {
        if (ev.data && ev.data.method === "ui/notifications/tool-result") {
          document.getElementById("out").innerHTML =
            "<pre>" + JSON.stringify(ev.data.params, null, 2) + "</pre>";
        }
      });
    </script>
  </body>
</html>`;

const defaultTemplate = (): AppTemplateConfig => ({
  title: msg("销售数据概览"),
  subtitle: msg("由 Database MCP Studio 通用渲染器驱动"),
  components: [
    { id: "c1", type: "metric_cards", title: msg("核心指标") },
    { id: "c2", type: "bar_chart", title: msg("分类销售额"), xField: "category", yField: "total" },
    { id: "c3", type: "table", title: msg("明细列表") },
  ],
});

export function AppsPage({ tenant, dark, item }: { tenant: string; dark: boolean; item?: AppItem }) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const apps = useQuery({ queryKey: ["apps", tenant], queryFn: () => api.listApps(tenant) });
  const fileRef = useRef<HTMLInputElement>(null);
  const iframeRef = useRef<HTMLIFrameElement>(null);

  const [initial] = useState(() => JSON.parse(item?.configJson || "{}") ?? {});
  const [name, setName] = useState(item?.name ?? "");
  const [savedName, setSavedName] = useState(item?.name);
  const [uri, setUri] = useState(item?.uri ?? "ui://");
  const [appType, setAppType] = useState<"html" | "template" | "remote">((item?.type as "html" | "template" | "remote") || "html");
  const [content, setContent] = useState(() => item?.content || defaultHtml());
  const [templateJson, setTemplateJson] = useState(() => JSON.stringify(item?.type === "template" ? initial : defaultTemplate(), null, 2));
  const [remoteUrl, setRemoteUrl] = useState<string>(initial.url || "");
  const [remoteSha, setRemoteSha] = useState<string>(initial.expectedSha256 || "");
  const [previewHtml, setPreviewHtml] = useState(appType === "html" ? content : "");
  const [samplePayload, setSamplePayload] = useState(
    JSON.stringify(
      {
        structuredContent: [
          { category: msg("云服务"), total: 15300, orders: 2 },
          { category: msg("硬件设备"), total: 4200, orders: 1 },
          { category: msg("技术支持"), total: 3100, orders: 1 },
        ],
      },
      null,
      2
    )
  );

  const draft = useDraft(JSON.stringify([name, uri, appType, content, templateJson, remoteUrl, remoteSha]));
  const previewSeq = useRef(0);
  const buildConfigObj = (): Record<string, unknown> => {
    if (appType === "template") {
      return JSON.parse(templateJson || "{}") as Record<string, unknown>;
    }
    if (appType === "remote") {
      return {
        url: remoteUrl.trim(),
        ...(remoteSha.trim() ? { expectedSha256: remoteSha.trim() } : {}),
      };
    }
    return {};
  };

  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      if (!savedName && apps.data?.some(a => a.name === name.trim())) throw new Error(msg("资源名称已存在，请使用其他名称"));
      return api.upsertApp(tenant, {
        name,
        uri,
        type: appType,
        mimeType: "text/html;profile=mcp-app",
        content: appType === "html" ? content : "",
        config: buildConfigObj(),
        enabled: item?.enabled ?? true,
        csp: JSON.parse(item?.cspJson || "{}") ?? {},
        prefersBorder: item?.prefersBorder,
      });
    },
    onSuccess: (savedApp, __, saved) => {
      setSavedName(savedApp.name);
      draft.saved(saved);
      qc.invalidateQueries({ queryKey: ["apps", tenant] });
      toast.success(msg("MCP App「{0}」已保存", name));
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const previewMut = useMutation({
    onMutate: () => ++previewSeq.current,
    mutationFn: () => {
      if (appType === "html") {
        return Promise.resolve({ html: content });
      }
      return api.previewApp(tenant, {
        name,
        uri,
        type: appType,
        config: buildConfigObj(),
      });
    },
    onSuccess: (res, _, seq) => {
      if (seq !== previewSeq.current) return;
      setPreviewHtml(res.html);
      setTimeout(sendPreviewResult, 150);
    },
    onError: (err: Error) => toast.error(msg("渲染预览失败：{0}", err.message)),
  });

  useEffect(() => {
    if (item?.type !== "template") return;
    const seq = ++previewSeq.current;
    api.previewApp(tenant, { name: item.name, uri: item.uri, type: "template", config: initial })
      .then(res => { if (seq === previewSeq.current) setPreviewHtml(res.html); })
      .catch(() => { if (seq === previewSeq.current) toast.error(msg("预览加载失败，请刷新预览")); });
    return () => { previewSeq.current++; };
  }, [tenant, item?.id, initial]);

  const sendLanguage = () => iframeRef.current?.contentWindow?.postMessage({ method: "studio/language", locale }, "*");
  useEffect(() => { sendLanguage(); }, [locale]);

  const sendPreviewResult = () => {
    try {
      const parsed = JSON.parse(samplePayload);
      iframeRef.current?.contentWindow?.postMessage(
        { jsonrpc: "2.0", method: "ui/notifications/tool-result", params: parsed },
        "*"
      );
    } catch (e) {
      toast.error(msg("示例 JSON 格式有误：{0}", (e as Error).message));
    }
  };

  const handleUpload = async (files: FileList | null) => {
    const file = files?.[0];
    if (!file) return;
    if (fileRef.current) fileRef.current.value = "";
    if (draft.dirty && !await ask({ title: msg("替换当前 HTML？"), description: msg("文件内容会覆盖尚未保存的修改。"), action: msg("替换内容") })) return;
    const seq = ++previewSeq.current;
    const text = await file.text();
    if (seq !== previewSeq.current) return;
    setAppType("html");
    setContent(text);
    setPreviewHtml(text);
    const stem = file.name.replace(/\.html?$/i, "").replace(/[^a-zA-Z0-9_-]/g, "_");
    if (stem && !savedName) {
      setName(stem);
      setUri(`ui://${stem}`);
    }
    toast.success(msg("已导入 HTML 文件：{0}", file.name));
  };



  return (
    <div className="workbench">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1>{name || msg("新建 MCP App")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
        </div>
        <div className="flex items-center gap-2">
          <Input
            ref={fileRef}
            type="file"
            accept=".html,.htm"
            className="hidden"
            onChange={(e) => handleUpload(e.target.files)}
          />
          <Button size="sm" variant="outline" onClick={() => fileRef.current?.click()}>
            <Upload className="size-3.5" />
            {msg("上传 HTML")}
          </Button>
          <Button
            size="sm"
            variant="outline"
            onClick={() => previewMut.mutate()}
            disabled={previewMut.isPending}
          >
            <Eye className="size-3.5" />
            {previewMut.isPending ? msg("渲染中...") : msg("刷新预览")}
          </Button>
          <Button size="sm" onClick={() => saveMut.mutate()} disabled={saveMut.isPending || !name}>
            <Save className="size-3.5" />
            {saveMut.isPending ? msg("保存中...") : msg("保存 App")}
          </Button>
        </div>
      </div>

      <Workbench kind="app" panels={[msg("资源配置"), msg("编辑器"), msg("沙箱预览")]}>
        {/* 左侧：资源列表与配置 */}
        <Card className="col-span-3 flex min-h-0 flex-col p-0 overflow-hidden">
          <h2 className="pane-heading border-b">{msg("应用配置")}</h2>
          <ScrollArea className="pane-body">
            <div className="space-y-4 text-xs">
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <Label className="text-xs">{msg("配置模式")}</Label>
                  <Tabs
                    value={appType}
                    onValueChange={v => {
                      previewSeq.current++;
                      setPreviewHtml("");
                      setAppType(v as "html" | "template" | "remote");
                    }}
                  >
                    <TabsList className="grid w-full grid-cols-3">
                      <TabsTrigger value="html" className="text-[11px]">
                        HTML
                      </TabsTrigger>
                      <TabsTrigger value="template" className="text-[11px]">
                        <LayoutGrid className="mr-1 size-3" />
                        {msg("模板")}
                      </TabsTrigger>
                      <TabsTrigger value="remote" className="text-[11px]">
                        <Globe className="mr-1 size-3" />
                        {msg("远程")}
                      </TabsTrigger>
                    </TabsList>
                  </Tabs>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="app-name" className="text-xs">{msg("资源名称")}</Label>
                  <Input
                    id="app-name" disabled={!!savedName || saveMut.isPending}
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value);
                      setUri(`ui://${e.target.value}`);
                    }}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="app-uri" className="text-xs">{msg("资源 URI")}</Label>
                  <Input
                    id="app-uri"
                    value={uri}
                    onChange={(e) => setUri(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>

                <div className="space-y-1.5 border-t pt-3">
                  <Label htmlFor="sample-json" className="text-xs">{msg("模拟工具返回数据 (JSON)")}</Label>
                  <Textarea
                    id="sample-json"
                    rows={5}
                    className="font-mono text-[11px]"
                    value={samplePayload}
                    onChange={(e) => setSamplePayload(e.target.value)}
                  />
                  <Button size="sm" variant="outline" className="w-full" onClick={sendPreviewResult}>
                    <Eye className="size-3.5" />
                    {msg("下发示例数据到预览")}
                  </Button>
                </div>
              </div>
            </div>
          </ScrollArea>
        </Card>

        {/* 中栏：模式编辑器 */}
        <Card className="col-span-5 flex flex-col overflow-hidden p-0">
          <div className="flex items-center justify-between border-b px-3 py-2 text-xs">
            <span className="font-medium text-muted-foreground">
              {appType === "html"
                ? msg("自包含 HTML 源码")
                : appType === "template"
                ? msg("可视化模板 Schema (JSON)")
                : msg("远程可信 UI 资源配置")}
            </span>
            <Badge variant="outline" className="font-mono text-[10px]">
              text/html;profile=mcp-app
            </Badge>
          </div>

          {appType === "html" && (
            <div className="min-h-0 flex-1">
              <Editor
                height="100%"
                defaultLanguage="html"
                theme={dark ? "vs-dark" : "light"}
                value={content}
                onChange={(v) => setContent(v ?? "")}
                options={{ minimap: { enabled: false }, fontSize: 12, automaticLayout: true }}
              />
            </div>
          )}

          {appType === "template" && (
            <div className="min-h-0 flex-1">
              <Editor
                height="100%"
                defaultLanguage="json"
                theme={dark ? "vs-dark" : "light"}
                value={templateJson}
                onChange={(v) => setTemplateJson(v ?? "{}")}
                options={{ minimap: { enabled: false }, fontSize: 12, automaticLayout: true }}
              />
            </div>
          )}

          {appType === "remote" && (
            <div className="space-y-4 p-4 text-xs">
              <div className="space-y-1.5">
                <Label htmlFor="remote-url">{msg("远程 HTTPS 地址")}</Label>
                <Input
                  id="remote-url"
                  value={remoteUrl}
                  onChange={(e) => setRemoteUrl(e.target.value)}
                  placeholder="https://cdn.example.com/apps/dashboard.html"
                  className="font-mono text-xs"
                />
                <p className="text-[11px] text-muted-foreground">
                  {msg("服务端强制要求 HTTPS，自动屏蔽内网/回环 IP（防 SSRF），限制重定向及 2 MB 体积上限。")}
                </p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="remote-sha">{msg("期望 SHA-256 摘要（可选）")}</Label>
                <Input
                  id="remote-sha"
                  value={remoteSha}
                  onChange={(e) => setRemoteSha(e.target.value)}
                  placeholder={msg("64 位十六进制哈希值")}
                  className="font-mono text-xs"
                />
              </div>
            </div>
          )}
        </Card>

        {/* 右栏：沙箱预览 */}
        <Card className="col-span-4 flex flex-col overflow-hidden p-0">
          <div className="flex items-center justify-between border-b px-3 py-2 text-xs">
            <span className="font-medium">{msg("沙箱宿主预览")}</span>
            <Badge variant="secondary" className="font-mono text-[10px]">
              sandbox="allow-scripts"
            </Badge>
          </div>
          {!previewHtml && <p className="p-4 text-sm text-muted-foreground">{msg("点击「刷新预览」渲染当前资源。")}</p>}
          <iframe
            ref={iframeRef}
            title={msg("MCP App 沙箱预览")}
            sandbox="allow-scripts"
            srcDoc={previewHtml}
            className="w-full flex-1 bg-white"
            onLoad={() => { sendLanguage(); sendPreviewResult(); }}
          />
        </Card>
      </Workbench>
    </div>
  );
}
