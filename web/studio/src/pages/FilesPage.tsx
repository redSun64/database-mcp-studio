import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { AppItem, ToolItem } from "@toolbox-studio/shared";
import { Copy, Download, Eye, FileCode2, Play, Save, Upload } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Arguments, parseArgs } from "@/components/Arguments";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { EDITOR_THEME, Editor } from "@/components/Workbench";
import { api } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { copyText } from "@/lib/workspace";
import { useDraft } from "@/hooks/use-draft";
import { legacyStarterHTML } from "@/lib/legacy-html";
import type { ToolParam } from "@/lib/tool-inputs";

type FilesPageProps = { tenant: string; item?: AppItem; done: () => void; dark: boolean };

function toolArgumentFields(tool?: ToolItem): ToolParam[] {
  if (!tool) return [];
  try {
    const config = JSON.parse(tool.configJson || "{}") as Record<string, unknown>;
    const groups = [config.templateParameters, config.parameters];
    const fields: ToolParam[] = [];
    for (const group of groups) {
      if (!Array.isArray(group)) continue;
      for (const raw of group) {
        if (!raw || typeof raw !== "object") continue;
        const field = raw as ToolParam;
        if (!field.name || field.valueFromParam) continue;
        fields.push({
          ...field,
          required: field.required !== false && field.default == null,
        });
      }
    }
    return fields;
  } catch {
    return [];
  }
}

function toolResultPayload(result: unknown) {
  if (result && typeof result === "object" && ("structuredContent" in result || "content" in result)) {
    return result;
  }
  let text = "null";
  try {
    text = JSON.stringify(result);
  } catch {
    /* keep null */
  }
  return { structuredContent: result, content: [{ type: "text", text }] };
}

function sanitizeResourceName(filename: string) {
  return filename
    .replace(/\.(html?|HTML?)$/, "")
    .trim()
    .replace(/[^a-zA-Z0-9_-]+/g, "_")
    .replace(/^_+|_+$/g, "");
}

export function FilesPage({ tenant, item, done, dark }: FilesPageProps) {
  const config = JSON.parse(item?.configJson || "{}");
  const initialName = item?.name ?? "";
  const initialPath = config.path || config.pendingPath || (initialName ? `./ui/${initialName}.html` : "./ui/app.html");

  const [name, setName] = useState(initialName);
  const [selectedFileName, setSelectedFileName] = useState<string>(() =>
    item ? (initialPath.split("/").pop() || `${item.name}.html`) : "",
  );
  const [dragging, setDragging] = useState(false);
  const [html, setHtml] = useState(() => {
    const existing = item?.content ?? "";
    if (existing.trim()) return existing;
    if (item?.type === "template") return legacyStarterHTML(item.name, item.configJson);
    return "";
  });
  const [viewTab, setViewTab] = useState<"preview" | "source">("preview");
  const [selectedToolName, setSelectedToolName] = useState("");
  const [argsText, setArgsText] = useState("{}");
  const [lastResult, setLastResult] = useState<{ value: unknown } | null>(null);
  const previewFrame = useRef<HTMLIFrameElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const qc = useQueryClient();
  const draft = useDraft(JSON.stringify([name, html]));
  const legacy = item?.type === "template";

  const effectivePath = item
    ? config.path || config.pendingPath || `./ui/${item.name}.html`
    : `./ui/${name.trim() || "app"}.html`;
  const effectiveUri = item?.uri || `ui://${name.trim() || "<resource_name>"}`;

  const base = useQuery({
    queryKey: ["file-base", tenant, item?.id],
    queryFn: () => api.draft(tenant),
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const tools = useQuery({ queryKey: ["tools", tenant], queryFn: () => api.listTools(tenant) });
  const boundTools = useMemo(
    () => (tools.data ?? []).filter((tool) => !!item && tool.uiResourceName === item.name),
    [tools.data, item],
  );
  const selectedTool = boundTools.find((tool) => tool.name === selectedToolName);
  const argumentFields = useMemo(() => toolArgumentFields(selectedTool), [selectedTool]);

  useEffect(() => {
    if (!boundTools.length) {
      if (selectedToolName) setSelectedToolName("");
      return;
    }
    if (!boundTools.some((tool) => tool.name === selectedToolName)) {
      setSelectedToolName(boundTools[0].name);
      setArgsText("{}");
    }
  }, [boundTools, selectedToolName]);

  const sendLanguage = () =>
    previewFrame.current?.contentWindow?.postMessage(
      { method: "studio/language", locale: document.documentElement.lang },
      "*",
    );
  const sendResult = (value: unknown) => {
    previewFrame.current?.contentWindow?.postMessage(
      { jsonrpc: "2.0", method: "ui/notifications/tool-result", params: toolResultPayload(value) },
      "*",
    );
  };

  async function handlePickedFile(file?: File | null) {
    if (!file) return;
    if (file.size > 2 * 1024 * 1024 || !/\.(html|htm)$/i.test(file.name)) {
      toast.error(msg("请选择 2 MiB 以内的 .html 文件"));
      return;
    }
    const content = await file.text();
    setHtml(content);
    setSelectedFileName(file.name);
    if (!item && !name.trim()) {
      const derived = sanitizeResourceName(file.name);
      if (derived) setName(derived);
    }
    setViewTab("preview");
    toast.success(msg("已载入文件 {0}", file.name));
  }

  const debug = useMutation({
    mutationFn: async () => {
      if (!selectedTool) throw new Error(msg("请选择已绑定的 MCP 工具"));
      const args = parseArgs(argsText);
      const toolConfig = JSON.parse(selectedTool.configJson || "{}") as Record<string, unknown>;
      const res = await api.debugTool(tenant, {
        name: selectedTool.name,
        type: selectedTool.type,
        sourceName: selectedTool.sourceName,
        description: selectedTool.description,
        config: toolConfig,
        arguments: args,
      });
      if (!res.ok) throw new Error(res.error || msg("工具调用失败"));
      return res;
    },
    onSuccess: (res) => {
      const value = res.result ?? null;
      setLastResult({ value });
      sendResult(value);
      toast.success(msg("工具「{0}」调用成功", selectedTool?.name ?? ""));
    },
    onError: (error: Error) => toast.error(msg("调用失败：{0}", error.message)),
  });

  const save = useMutation({
    mutationFn: async () => {
      if (!base.data || !html.trim() || !name.trim()) throw Error(msg("请先选择 HTML 文件并填写资源名"));
      if (!item && (await api.listApps(tenant)).some((a) => a.name === name.trim())) {
        throw Error(msg("资源名称已存在，请使用其他名称"));
      }
      const form = new FormData();
      form.set("baseRevision", base.data.revision);
      form.set(
        "yaml",
        JSON.stringify({
          kind: "resource",
          name: name.trim(),
          type: "file",
          path: effectivePath,
          ui: true,
          uri: item?.uri,
          mimeType: item?.mimeType,
          prefersBorder: item?.prefersBorder,
          csp: JSON.parse(item?.cspJson || "{}"),
          permissions: config.permissions,
          description: config.description,
        }),
      );
      form.append(
        "files",
        new File([html], effectivePath.split("/").pop() || "index.html", { type: "text/html" }),
      );
      return api.editDraft(tenant, form, false);
    },
    onSuccess: async () => {
      draft.saved(JSON.stringify([name, html]));
      await qc.invalidateQueries({ queryKey: ["apps", tenant] });
      toast.success(msg("草稿已保存，尚未发布"));
      done();
    },
  });

  const bindingSnippet = `ui:\n  resource: ${name.trim() || "<resource_name>"}`;

  return (
    <section className="space-y-4">
      <div className="page-heading">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1>{item?.name ?? msg("上传 MCP-App 文件")}</h1>
            <Badge variant="secondary" className="font-mono text-xs">
              {effectiveUri}
            </Badge>
          </div>
          <p className="text-xs text-muted-foreground">
            {item
              ? msg("编辑当前 HTML 资源内容与实时预览；保存后在 YAML 配置中通过 ui.resource 绑定到对应工具。")
              : msg("上传自包含的单文件 HTML 资源；保存后在 YAML 配置中通过 ui.resource 绑定到对应工具。")}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {html && (
            <Button
              variant="outline"
              onClick={() => {
                const link = document.createElement("a");
                link.href = URL.createObjectURL(new Blob([html], { type: "text/html" }));
                link.download = effectivePath.split("/").pop() || "index.html";
                link.click();
                setTimeout(() => URL.revokeObjectURL(link.href), 1000);
              }}
            >
              <Download />
              {msg("下载")}
            </Button>
          )}
          <Button
            disabled={!html.trim() || !name.trim() || !base.data || save.isPending}
            onClick={() => save.mutate()}
          >
            {item ? <Save /> : <Upload />}
            {item ? msg("保存修改") : msg("保存 HTML")}
          </Button>
        </div>
      </div>

      {legacy && (
        <Alert>
          <AlertDescription>{msg("当前为历史模板资源，保存后转换为 HTML 资源。")}</AlertDescription>
        </Alert>
      )}
      {(base.error || save.error) && (
        <p className="text-sm text-destructive" role="alert">
          {(base.error || save.error)?.message}
        </p>
      )}

      {!item ? (
        /* Create Mode: Direct File Upload + Resource Name & YAML Linkage */
        <Card className="gap-4 p-4">
          <input
            ref={fileInputRef}
            id="file-input"
            type="file"
            accept=".html,.htm"
            disabled={save.isPending}
            className="hidden"
            onChange={async (e) => {
              await handlePickedFile(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
          <div
            role="button"
            tabIndex={0}
            onClick={() => fileInputRef.current?.click()}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                fileInputRef.current?.click();
              }
            }}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={async (e) => {
              e.preventDefault();
              setDragging(false);
              await handlePickedFile(e.dataTransfer.files?.[0]);
            }}
            className={
              "flex cursor-pointer flex-col items-center justify-center gap-2 rounded-lg border border-dashed p-5 text-center transition " +
              (dragging
                ? "border-primary bg-primary/5"
                : "border-border bg-muted/20 hover:border-primary/50 hover:bg-muted/40")
            }
          >
            <Upload className="size-6 text-primary" />
            <div className="text-sm font-medium text-foreground">
              {selectedFileName
                ? msg("已载入：{0}（点击或拖拽替换文件）", selectedFileName)
                : msg("点击选择本地 .html 文件，或拖拽文件到此区域")}
            </div>
            <p className="text-xs text-muted-foreground">
              {msg("支持自包含单文件 HTML，大小上限 2 MiB，无需手动复制粘贴源码。")}
            </p>
          </div>

          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="file-name" className="text-xs">
                {msg("资源名")}
              </Label>
              <Input
                id="file-name"
                disabled={save.isPending}
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="sales_dashboard"
                className="font-mono text-xs"
              />
              <p className="text-2xs text-muted-foreground">
                {msg("保存后自动按资源名归档，无需手动配置本地路径。")}
              </p>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <Label className="text-xs">{msg("YAML 工具绑定声明")}</Label>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => copyText(bindingSnippet)}
                    className="inline-flex items-center gap-1 text-2xs text-primary hover:underline"
                  >
                    <Copy className="size-3" />
                    {msg("复制")}
                  </button>
                  <a href="#yaml" className="text-2xs text-primary hover:underline">
                    {msg("去 YAML 配置 →")}
                  </a>
                </div>
              </div>
              <pre className="rounded-md border bg-muted/40 px-2.5 py-1.5 font-mono text-2xs leading-snug">
                {bindingSnippet}
              </pre>
            </div>
          </div>
        </Card>
      ) : (
        /* Edit Mode: Compact YAML Binding Strip (No Upload Box) */
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/20 px-3.5 py-2 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium text-muted-foreground">{msg("YAML 工具绑定声明")}</span>
            <code className="rounded bg-muted px-2 py-0.5 font-mono text-2xs">
              ui: &#123; resource: {name} &#125;
            </code>
          </div>
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={() => copyText(bindingSnippet)}
              className="inline-flex items-center gap-1 text-2xs text-primary hover:underline"
            >
              <Copy className="size-3" />
              {msg("复制")}
            </button>
            <a href="#yaml" className="text-2xs text-primary hover:underline">
              {msg("去 YAML 配置 →")}
            </a>
          </div>
        </div>
      )}

      {/* Preview / Source + Tool Binding Debugger */}
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.15fr)_minmax(360px,0.85fr)]">
        <Card className="flex min-h-[500px] min-w-0 flex-col gap-0 overflow-hidden p-0">
          <div className="flex items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
            <Tabs value={viewTab} onValueChange={(v) => setViewTab(v as "preview" | "source")}>
              <TabsList className="h-7">
                <TabsTrigger value="preview" className="gap-1.5 px-2.5 text-xs">
                  <Eye className="size-3.5" />
                  {msg("界面预览")}
                </TabsTrigger>
                <TabsTrigger value="source" className="gap-1.5 px-2.5 text-xs">
                  <FileCode2 className="size-3.5" />
                  {msg("HTML 源码")}
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <span className="font-mono text-2xs text-muted-foreground">
              {html ? `${(new Blob([html]).size / 1024).toFixed(1)} KB` : "HTML · 2 MiB"}
            </span>
          </div>

          <Tabs value={viewTab} className="flex min-h-0 flex-1 flex-col gap-0">
            <TabsContent value="preview" className="mt-0 min-h-0 flex-1">
              {html.trim() ? (
                <iframe
                  ref={previewFrame}
                  className="h-[480px] w-full bg-white"
                  title={msg("文件预览")}
                  sandbox="allow-scripts"
                  srcDoc={html}
                  onLoad={() => {
                    sendLanguage();
                    if (lastResult) sendResult(lastResult.value);
                  }}
                />
              ) : (
                <div className="flex h-[480px] flex-col items-center justify-center gap-2 p-6 text-center text-sm text-muted-foreground">
                  <Upload className="size-6 opacity-50" />
                  <p>{msg("请先选择或拖拽本地 .html 文件，上传后将在此实时预览。")}</p>
                </div>
              )}
            </TabsContent>
            <TabsContent value="source" className="mt-0 min-h-0 flex-1">
              <Editor
                language="html"
                theme={dark ? EDITOR_THEME.dark : EDITOR_THEME.light}
                height="480px"
                value={html}
                onChange={(value) => setHtml(value ?? "")}
                options={{
                  readOnly: save.isPending,
                  automaticLayout: true,
                  minimap: { enabled: false },
                  scrollBeyondLastLine: false,
                  fontSize: 13,
                  lineHeight: 21,
                  wordWrap: "on",
                }}
              />
            </TabsContent>
          </Tabs>
        </Card>

        <Card className="flex min-w-0 flex-col gap-3 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Label className="text-xs font-medium">{msg("选择已绑定工具")}</Label>
            {boundTools.length > 0 ? (
              <Select
                value={selectedToolName}
                onValueChange={(value) => {
                  setSelectedToolName(value);
                  setArgsText("{}");
                  setLastResult(null);
                }}
              >
                <SelectTrigger aria-label={msg("选择已绑定工具")} className="h-8 min-w-[200px] flex-1 text-xs">
                  <SelectValue placeholder={msg("选择已绑定工具")} />
                </SelectTrigger>
                <SelectContent>
                  {boundTools.map((tool) => (
                    <SelectItem key={tool.id} value={tool.name}>
                      {tool.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <span className="text-xs text-muted-foreground">{msg("暂无绑定工具")}</span>
            )}
          </div>
          {selectedTool?.description && (
            <p className="line-clamp-2 text-2xs leading-5 text-muted-foreground" title={selectedTool.description}>
              {selectedTool.description}
            </p>
          )}
          {!item || boundTools.length === 0 ? (
            <p className="text-xs leading-5 text-muted-foreground">
              {msg("当前资源尚未绑定工具，请在 YAML 中通过 ui.resource 绑定。")}
            </p>
          ) : (
            <>
              {argumentFields.length === 0 ? (
                <p className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
                  {msg("该工具没有调用参数，可直接运行并预览。")}
                </p>
              ) : (
                <>
                  <div className="rounded-md border bg-muted/30 p-3 text-xs">
                    <div className="mb-2 font-medium">{msg("参数预览")}</div>
                    <div className="max-h-[24vh] space-y-2 overflow-auto pr-1">
                      {argumentFields.map((field) => (
                        <div key={field.name} className="space-y-0.5">
                          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                            <code className="font-mono text-xs text-foreground">{field.name}</code>
                            <span className="text-2xs text-muted-foreground">
                              {field.type} · {field.required ? msg("必填") : msg("可选")}
                            </span>
                            {field.default != null && (
                              <span className="text-2xs text-muted-foreground">
                                {msg("默认值")} {JSON.stringify(field.default)}
                              </span>
                            )}
                          </div>
                          {!!field.allowedValues?.length && (
                            <div className="flex flex-wrap gap-1">
                              {field.allowedValues.map((value, i) => (
                                <code
                                  key={i}
                                  className="rounded bg-muted px-1.5 py-0.5 font-mono text-2xs text-muted-foreground"
                                >
                                  {String(value)}
                                </code>
                              ))}
                            </div>
                          )}
                          {field.description && (
                            <p className="leading-5 text-muted-foreground">{field.description}</p>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                  <div className="max-h-[32vh] overflow-auto pr-1">
                    <Arguments fields={argumentFields} raw={argsText} setRaw={setArgsText} />
                  </div>
                </>
              )}
              <Button size="sm" onClick={() => debug.mutate()} disabled={debug.isPending || !selectedTool}>
                <Play />
                {debug.isPending ? msg("执行中…") : msg("运行并预览")}
              </Button>
            </>
          )}
          {debug.isError && (
            <p role="alert" className="text-xs text-destructive">
              {(debug.error as Error).message}
            </p>
          )}
          {debug.isSuccess && !debug.isPending && (
            <p className="text-xs text-muted-foreground">
              {msg("工具「{0}」调用成功", selectedTool?.name ?? "")}
              {typeof debug.data?.durationMs === "number" ? ` · ${debug.data.durationMs} ms` : ""}
            </p>
          )}
        </Card>
      </div>
    </section>
  );
}
