import { msg, locale } from "@/lib/i18n";
import { englishSchemas } from "@/lib/schema-labels";
import { relationType, quoteIdentifier, sampleQuery } from "@/lib/sql";
import { Arguments, parseArgs } from "@/components/Arguments";
import { useDraft } from "@/hooks/use-draft";
import { Filter, matches } from "@/components/Filter";
import { outputFields } from "@/lib/output-fields";
import { bindings, layoutSql, type Binding } from "@/lib/sql-bindings";
import { useEffect, useMemo, useRef, useState } from "react";
import type { OnMount } from "@monaco-editor/react";
import { Editor, Splitter, Workbench } from "@/components/Workbench";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { SourceIcon } from "@/components/SourcePicker";
import { DynamicForm, formConfig } from "@/components/DynamicForm";
import type { ToolItem, TypeDescriptor } from "@toolbox-studio/shared";
import { ChevronDown, ChevronRight, Play, Plus, Save, Table2, Trash2, X, PanelBottom } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";

import { Badge } from "@/components/ui/badge";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Disclosure } from "@/components/Disclosure";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ToolResult } from "@/components/ToolResult";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";

interface ToolParam {
  name: string;
  type: string;
  description: string;
  required?: boolean;
}



const DIALECT_HINTS: Record<string, string> = {
  get sqlite() { return msg("使用 ?1 或 ? 按顺序绑定。:name 需先转为编号。"); },
  get postgres() { return msg("占位符使用 $1, $2 ...（按参数列表顺序绑定）。"); },
  get mysql() { return msg("占位符使用 ?（按参数列表顺序绑定）。"); },
  get clickhouse() { return msg("请按语句中的参数顺序配置输入参数。"); },
  get mssql() { return msg("占位符使用 @p1, @p2 或 @param_name。"); },
};

function defaults(mode?: TypeDescriptor) {
  const values: Record<string, unknown> = {};
  for (const field of mode?.fields ?? []) {
    if (field.default !== undefined) values[field.name] = field.default;
    if (field.name === "commands") values.commands = [["PING"]];
    if (field.name === "filterPayload") values.filterPayload = "{}";
  }
  return values;
}

function sample(type: string) {
  if (type.endsWith("-sql")) return "SELECT 1 AS ok;";
  if (type.endsWith("-cypher")) return "RETURN 1 AS ok";
  if (type.endsWith("-esql")) return "ROW ok = 1";
  return "";
}

interface ToolsPageProps {
  tenant: string;
  dark: boolean;
  item?: ToolItem;
  onBind: (name: string) => void;
  initialDraft?: { sourceName: string; sql: string } | null;
  onClearInitialDraft?: () => void;
}

export function ToolsPage({ tenant, dark, item, onBind, initialDraft, onClearInitialDraft }: ToolsPageProps) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const schemas = useQuery({ queryKey: ["schemas"], queryFn: api.getSchemas, select: locale === "en" ? englishSchemas : undefined });
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });
  const tools = useQuery({ queryKey: ["tools", tenant], queryFn: () => api.listTools(tenant) });
  const apps = useQuery({ queryKey: ["apps", tenant], queryFn: () => api.listApps(tenant) });

  const [initial] = useState(() => JSON.parse(item?.configJson || "{}") ?? {});
  const [name, setName] = useState(item?.name ?? "");
  const [savedName, setSavedName] = useState(item?.name);
  const [sourceName, setSourceName] = useState(item?.sourceName ?? "");
  const [toolType, setToolType] = useState(item?.type ?? "");
  const [options, setOptions] = useState<Record<string, unknown>>(() => {
    const extra = { ...initial };
    delete extra.statement;
    delete extra.query;
    delete extra.parameters;
    return extra;
  });
  const [description, setDescription] = useState(item?.description ?? "");
  const [height, setHeight] = useState(43);
  const [panel, setPanel] = useState(1);
  const [debugOpen, setDebugOpen] = useState(false);
  const [debugTab, setDebugTab] = useState("args");
  const debugButton = useRef<HTMLButtonElement>(null);
  const debugPane = useRef<HTMLDivElement>(null);
  function openDebug() {
    setPanel(1);
    setDebugOpen(true);
    setDebugTab("args");
    requestAnimationFrame(() => {
      const pane = debugPane.current;
      pane?.scrollIntoView({ block: "nearest" });
      const firstField = pane?.querySelector<HTMLElement>('[role="tabpanel"]:not([hidden]) :is(input,textarea,[role=combobox])');
      (firstField ?? pane?.querySelector<HTMLElement>(".run-tool"))?.focus({ preventScroll: true });
    });
  }
  function closeDebug() {
    setDebugOpen(false);
    debugButton.current?.focus();
  }
  const editorRef = useRef<Parameters<OnMount>[0] | null>(null);
  function insertField(field: string) {
    insertText(quoteIdentifier(field, toolType));
  }
  function insertText(text: string) {
    const editor = editorRef.current;
    const selection = editor?.getSelection();
    if (!editor || !selection) {
      setStatement(prev => [prev, text].filter(Boolean).join(" "));
      return;
    }
    editor.pushUndoStop();
    editor.executeEdits("insert", [{ range: selection, text, forceMoveMarkers: true }]);
    editor.pushUndoStop();
    editor.focus();
  }
  const [statement, setStatement] = useState<string>(initial.statement ?? initial.query ?? "");
  const [params, setParams] = useState<ToolParam[]>(initial.parameters ?? []);
  const [uiResourceName, setUiResourceName] = useState(item?.uiResourceName || "__none__");
  const [debugArgs, setDebugArgs] = useState("{}");
  const [debugOutput, setDebugOutput] = useState<{
    ok: boolean;
    durationMs?: number;
    result?: unknown;
    error?: string;
  } | null>(null);

  const selectedSource = sources.data?.find(s => s.name === sourceName);
  const sourceType = selectedSource?.type ?? "";
  const availableModes = schemas.data?.tools.filter(m => m.sourceType === sourceType) ?? [];
  const activeMode = availableModes.find(m => m.type === toolType);
  const fields = activeMode?.fields ?? [];
  const acceptsParams = fields.some(f => f.name === "parameters");
  const queryKey = fields.find(f => ["statement", "query"].includes(f.name))?.name;
  const dynamic = toolType.includes("-execute-");
  const lang = toolType.split("-").at(-1) ?? "";
  const commandMode = fields.some(f => f.name === "commands" && f.type === "array");
  const code = dynamic || !!queryKey || commandMode;
  const extraFields = fields.filter(f => !["parameters", "statement", "query"].includes(f.name) && !(commandMode && f.name === "commands"));
  const editorValue = commandMode
    ? typeof options.commands === "string" ? options.commands : JSON.stringify(options.commands ?? [], null, 2)
    : statement;
  const sqlMode = lang === "sql" && code;
  const linkable = sqlMode && acceptsParams && !dynamic && ["sqlite", "postgres", "mysql", "mssql"].includes(sourceType);
  const parsed = useMemo(() => bindings(linkable ? statement : "", sourceType), [linkable, statement, sourceType, locale]);
  const needsConversion = linkable && parsed.converted !== statement;
  const bound = (slot: Binding) => slot.named ? params.find(p => p.name === slot.name) : params[slot.index - 1];
  const missing = parsed.items.filter(b => !bound(b)?.name.trim());
  const mismatch = parsed.items.length !== params.length || missing.length > 0;
  const sqlHint = DIALECT_HINTS[sourceType];
  function replaceSql(next: string) {
    if (next === statement) return;
    const editor = editorRef.current;
    const model = editor?.getModel();
    if (!editor || !model) { setStatement(next); return; }
    editor.pushUndoStop();
    editor.executeEdits("studio.sql", [{ range: model.getFullModelRange(), text: next }]);
    editor.pushUndoStop();
    editor.focus();
  }
  function insertPlaceholder() {
    const number = parsed.items.length + 1;
    const named = parsed.items.some(slot => slot.named);
    let suffix = number;
    while (parsed.items.some(b => b.name === "param" + suffix)) suffix++;
    const marker = sourceType === "mysql" ? "?" : sourceType === "postgres" ? "$" + number :
      sourceType === "mssql" ? (named ? "@param" + suffix : "@p" + number) :
      named ? ":param" + suffix : parsed.items.some(b => b.marker === "?") ? "?" : "?" + number;
    insertText(marker);
  }
  function selectSlot(slot: Binding) {
    const editor = editorRef.current;
    const model = editor?.getModel();
    if (!editor || !model) return;
    const pos = model.getPositionAt(slot.start);
    editor.setSelection({ startLineNumber: pos.lineNumber, startColumn: pos.column, endLineNumber: pos.lineNumber, endColumn: pos.column + slot.marker.length });
    editor.revealPositionInCenterIfOutsideViewport(pos);
    editor.focus();
  }
  function syncParams() {
    if (parsed.warning) return;
    const next = [...params];
    const used = new Set(params.map(p => p.name));
    for (const slot of parsed.items) {
      const idx = slot.named ? next.findIndex(p => p.name === slot.name) : slot.index - 1;
      if (next[idx]?.name.trim()) continue;
      let name = slot.name;
      for (let n = 2; used.has(name); n++) name = slot.name + "_" + n;
      used.add(name);
      if (next[idx]) next[idx] = { ...next[idx], name };
      else next.push({ name, type: "string", description: name });
    }
    if (needsConversion) {
      // SQLite binds the Go slice by ordinal. Match existing names even if ordered differently.
      const converted = bindings(statement, sourceType, next.map(p => p.name));
      replaceSql(converted.converted);
    }
    setParams(next);
    toast.success(msg("已同步参数，请核对参数类型"), { id: "sql-params" });
  }
  function updateParams(next: ToolParam[]) {
    // Migrate a debug value only when its destination is unambiguous.
    try {
      const values = parseArgs(debugArgs);
      const old = params.find((p, i) => p.name && p.name !== next[i]?.name && !next.some(n => n.name === p.name));
      if (old && Object.hasOwn(values, old.name)) {
        const renamed = next.length === params.length ? next[params.indexOf(old)]?.name : "";
        if (renamed && !Object.hasOwn(values, renamed)) {
          setDebugArgs(JSON.stringify({ ...Object.fromEntries(Object.entries(values).filter(([k]) => k !== old.name)), [renamed]: values[old.name] }, null, 2));
        } else if (next.length < params.length) {
          delete values[old.name];
          setDebugArgs(JSON.stringify(values, null, 2));
        }
      }
    } catch { /* Keep partially typed JSON verbatim. */ }
    setParams(next);
  }
  const missingDatabase = sourceType === "mysql" && !String(selectedSource?.config?.database ?? "").trim();
  const browse = !missingDatabase && ["sqlite", "mysql", "postgres"].includes(sourceType);
  const schemaQuery = useQuery({
    queryKey: ["source-schema", tenant, sourceName],
    queryFn: () => api.getSourceSchema(tenant, sourceName),
    enabled: browse && !!sourceName,
  });
  const draft = useDraft(JSON.stringify([name, sourceName, toolType, description, statement, options, params, uiResourceName]));

  async function switchMode(mode: TypeDescriptor, text?: string) {
    if (toolType && mode.type !== toolType && (statement !== sample(toolType) || params.length || JSON.stringify(options) !== JSON.stringify(defaults(activeMode))) &&
      !await ask({ title: msg("切换工具类型？"), description: msg("当前语句、操作配置与调用参数将被重置。"), action: msg("切换类型") })) return false;
    setToolType(mode.type);
    setOptions(defaults(mode));
    setStatement(text || sample(mode.type));
    setParams([]);
    setDebugArgs("{}");
    setDebugTab("args");
    setDebugOutput(null);
    return true;
  }

  useEffect(() => {
    if (item || sourceName || !schemas.data || !sources.data?.length) return;
    const first = initialDraft ? sources.data.find(s => s.name === initialDraft.sourceName) : sources.data[0];
    const mode = first && schemas.data.tools.find(m => m.sourceType === first.type);
    if (!first || !mode) return;
    if (!draft.dirty && !initialDraft?.sql) draft.replace();
    setSourceName(first.name);
    switchMode(mode, initialDraft?.sql);
    onClearInitialDraft?.();
  }, [sources.data, schemas.data, sourceName, initialDraft, item]);

  const buildConfig = () => {
    if (!activeMode) throw new Error(msg("请先选择与数据源匹配的工具类型"));
    if (needsConversion) throw new Error(msg("请在 SQL 下方点击「转换并同步」，将 SQLite 命名参数转为编号。"));
    const cfg = formConfig(extraFields, options);
    if (commandMode) {
      let commands: unknown;
      try { commands = JSON.parse(editorValue); }
      catch { throw new Error(msg("命令不是有效的 JSON，请检查引号和括号")); }
      if (!Array.isArray(commands) || !commands.length || commands.some(cmd =>
        !Array.isArray(cmd) || !cmd.length || cmd.some(part => typeof part !== "string") || !cmd[0].trim()
      )) throw new Error(msg("每条命令请使用字符串数组，例如 [[\"GET\", \"$key\"]]"));
      cfg.commands = commands;
    }
    if (queryKey) {
      if (!statement.trim()) throw new Error(msg("请填写查询语句"));
      cfg[queryKey] = statement;
    }
    if (acceptsParams && params.length) cfg.parameters = params;
    return cfg;
  };

  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      if (params.some(p => !p.name.trim()) || new Set(params.map(p => p.name)).size !== params.length) {
        throw new Error(msg("参数名不能为空或重复"));
      }
      if (!savedName && tools.data?.some(t => t.name === name.trim())) throw new Error(msg("工具名称已存在，请使用其他名称"));
      return api.upsertTool(tenant, {
        name,
        type: toolType,
        sourceName,
        description,
        config: buildConfig(),
        uiResourceName: uiResourceName === "__none__" ? "" : uiResourceName,
        authRequired: JSON.parse(item?.authRequiredJson || "[]") ?? [],
        enabled: item?.enabled ?? true,
      });
    },
    onSuccess: (savedTool, __, saved) => {
      setSavedName(savedTool.name);
      draft.saved(saved);
      qc.invalidateQueries({ queryKey: ["tools", tenant] });
      toast.success(msg("工具「{0}」已保存", name));
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const lastRequest = useRef("");
  const requestKey = JSON.stringify([sourceName, toolType, statement, params, options, debugArgs]);
  const output = useMemo(() => debugOutput?.ok ? outputFields(debugOutput.result) : null, [debugOutput, locale]);
  const debugMut = useMutation({
    onMutate: () => {
      lastRequest.current = requestKey;
      setDebugTab("table");
      setDebugOutput(null);
    },
    mutationFn: () => {
      const args = parseArgs(debugArgs);
      if (dynamic) args[lang === "esql" ? "query" : lang] = statement;
      return api.debugTool(tenant, {
        name: name.trim() || "preview_query",
        type: toolType,
        sourceName,
        description,
        config: buildConfig(),
        arguments: args,
      });
    },
    onSuccess: (res) => {
      setDebugOutput(res);
      if (!res.ok) toast.error(res.error ?? msg("调试执行失败"));
    },
    onError: (err: Error) => {
      setDebugOutput({ ok: false, error: err.message });
      toast.error(msg("执行错误：{0}", err.message));
    },
  });


  useEffect(() => {
    const run = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.isComposing || document.querySelector('[role="dialog"],[role="alertdialog"]')) return;
      if (event.key.toLowerCase() === "s") {
        event.preventDefault();
        if (!saveMut.isPending && sourceName && name.trim()) saveMut.mutate();
      } else if (event.key === "Enter") {
        event.preventDefault();
        if (!activeMode || !sourceName || debugMut.isPending || event.repeat) return;
        if (!debugOpen || panel !== 1) openDebug();
        else debugMut.mutate();
      }
    };
    window.addEventListener("keydown", run, true);
    return () => window.removeEventListener("keydown", run, true);
  });



  const [filter, setFilter] = useState("");
  const visible = (schemaQuery.data?.tables ?? []).filter(t => matches(filter, t.name, relationType(t.type), ...(t.columns ?? []).map(c => c.name)));

  return (
    <div className="workbench">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1>{name || msg("新建自定义工具")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
        </div>
        <div className="flex items-center gap-2">
          {!!savedName && !draft.dirty && <Button variant="ghost" size="sm" onClick={() => onBind(savedName)}>{msg("创建端点")}</Button>}
          <Button ref={debugButton} variant={debugOpen ? "secondary" : "outline"} size="sm"
            aria-expanded={debugOpen && panel === 1} title={msg("打开调试面板 · Ctrl + Enter")}
            onClick={() => debugOpen && panel === 1 ? closeDebug() : openDebug()} disabled={!activeMode}>
            <PanelBottom />{debugOpen && panel === 1 ? msg("收起调试") : msg("调试")}
          </Button>
          <Button size="sm" onClick={() => saveMut.mutate()} disabled={saveMut.isPending || !name.trim() || !activeMode}>
            <Save className="size-3.5" />
            {saveMut.isPending ? msg("保存中...") : msg("保存工具")}
          </Button>
        </div>
      </div>

      <Workbench kind="sql" activePanel={panel} onPanelChange={setPanel} panels={[msg("数据源"), msg("编辑"), msg("工具配置")]}>
        <Card className="col-span-3 flex min-h-0 flex-col p-0 overflow-hidden">
          <h2 className="pane-heading border-b">{msg("数据与结构")}</h2>
          <ScrollArea className="pane-body">
            <div className="space-y-4">
              <div className="space-y-1.5">
                <Label className="text-xs">{msg("关联数据源")}</Label>
                <Select value={sourceName} disabled={debugMut.isPending || saveMut.isPending} onValueChange={async value => {
                  const type = sources.data?.find(s => s.name === value)?.type;
                  const mode = schemas.data?.tools.find(m => m.sourceType === type);
                  if (!mode || (type !== sourceType && !await switchMode(mode))) return;
                  setSourceName(value);
                  setDebugOutput(null);
                  setDebugTab("args");
                  setDebugArgs("{}");
                }}>
                  <SelectTrigger aria-label={msg("关联数据源")} className="h-8 w-full text-xs">
                    <SelectValue placeholder={msg("选择数据源...")} />
                  </SelectTrigger>
                  <SelectContent>
                    {(sources.data ?? []).map((s) => (
                      <SelectItem key={s.id} value={s.name}>
                        <SourceIcon type={s.type} />{s.name} ({s.type})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {schemas.isError ? <p role="alert">{msg("读取工具类型失败")} <Button variant="link" onClick={() => schemas.refetch()}>{msg("重试")}</Button></p> :
                !sources.data?.length && sources.isSuccess ? <Button asChild variant="link"><a href="#connections/new">{msg("先创建数据源 →")}</a></Button> :
                <div className="mode-list">
                  <Label className="text-xs">{msg("可用操作")}</Label>
                  {availableModes.map(m => <Button variant="surface" size="fit" key={m.type} disabled={saveMut.isPending || debugMut.isPending} aria-pressed={toolType === m.type}
                    onClick={() => { if (m.type !== toolType) switchMode(m); }}>{m.label}<ChevronRight size={14} /></Button>)}
                  {!activeMode && toolType && schemas.isSuccess && <p role="alert">{msg("当前工具类型不可用，请检查关联数据源。")}</p>}
                </div>}
              {missingDatabase && selectedSource && <div className="border-t pt-3 text-xs leading-5 text-muted-foreground">
                <p>{msg("未指定数据库，无法浏览表结构。")}</p>
                <a className="text-primary hover:underline" href={"#connections/" + selectedSource.id}>{msg("去数据源填写数据库名称 →")}</a>
              </div>}
              {browse && <div className="border-t pt-3">
                <Filter value={filter} change={setFilter} label={msg("搜索表、视图或字段")} empty={!visible.length} />
                {sources.isError || schemaQuery.isError ? (
                  <p role="alert" className="text-xs text-destructive">{msg("读取失败：")}{sources.error?.message ?? schemaQuery.error?.message}</p>
                ) : !sourceName ? (
                  <p className="text-xs text-muted-foreground">{msg("请先添加数据源，再到参数配置中选择连接。")}</p>
                ) : schemaQuery.isLoading ? (
                  <p className="text-xs text-muted-foreground">{msg("正在加载表结构...")}</p>
                ) : (schemaQuery.data?.tables ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">{msg("暂无可用表结构。")}</p>
                ) : (
                  <div className="space-y-2.5">
                    {["table", "view", "materialized_view"].map(type => {
                      const group = visible.filter(t => t.type === type);
                      return group.length > 0 && <div key={type}>
                        <h3 className="px-2 py-1 text-xs text-muted-foreground">{relationType(type)} · {group.length}</h3>
                        {group.map((tbl) => (
                      <Disclosure key={tbl.name} title={<><Table2 className="size-3 shrink-0" /><span className="truncate font-mono">{tbl.name}</span></>}>
                        <Button variant="link" size="sm" className="pl-5 text-xs" onClick={async () => {
                          if (!statement.trim() || await ask({ title: msg("替换当前 SQL？"), description: msg("将生成查询「{0}」前 50 行的示例语句。", tbl.name), action: msg("替换语句") })) {
                            setStatement(sampleQuery(tbl.name, toolType));
                          }
                        }}>{msg("生成查询 · 前 50 行")}</Button>
                        <div className="space-y-0.5 pl-5">
                          {(tbl.columns ?? []).map((c) => (
                            <Button variant="ghost" size="fit"
                              key={c.name}
                              className="flex w-full justify-between rounded px-1 py-0.5 text-left font-mono text-[11px] text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                              onClick={() => insertField(c.name)}
                              title={msg("在光标位置插入字段名")}
                            >
                              <span className="truncate">{c.name}</span>
                              <span className="shrink-0">{c.type}</span>
                            </Button>
                          ))}
                        </div>
                      </Disclosure>
                        ))}
                      </div>;
                    })}
                  </div>
                )}
              </div>}
            </div>
          </ScrollArea>
        </Card>
        <div className="col-span-6 flex min-h-0 flex-col">
          <Card className="flex min-h-[240px] flex-1 flex-col overflow-hidden p-0">
            <div className="sql-toolbar flex items-center border-b px-3 py-1 text-xs">
              <span className="font-medium text-muted-foreground">
                {dynamic ? msg("调试语句 · 不随工具保存") : activeMode?.label ?? msg("选择数据源")}
              </span>
              {sqlMode && <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="sm">{msg("SQL 辅助")}<ChevronDown /></Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-44">
                  {linkable && <DropdownMenuItem disabled={!!parsed.warning || parsed.items.length >= 256} onSelect={insertPlaceholder}>{msg("插入占位符")}</DropdownMenuItem>}
                  <DropdownMenuItem onSelect={() => replaceSql(layoutSql(statement, sourceType))}>{msg("分行排版")}</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>}
              {commandMode && <code className="text-muted-foreground">JSON</code>}
            </div>
            {code ? <div className="min-h-0 flex-1">
              <Editor key={toolType}
                onMount={editor => {
                  editorRef.current = editor;
                  editor.onDidDispose(() => { if (editorRef.current === editor) editorRef.current = null; });
                }}
                height="100%"
                defaultLanguage={commandMode ? "json" : sqlMode ? "sql" : "plaintext"}
                theme={dark ? "vs-dark" : "light"}
                value={editorValue}
                onChange={v => commandMode ? setOptions(prev => ({ ...prev, commands: v ?? "" })) : setStatement(v ?? "")}
                options={{
                  minimap: { enabled: false },
                  fontSize: 14,
                  lineHeight: 23,
                  lineNumbersMinChars: 3,
                  folding: false,
                  wordBasedSuggestions: "currentDocument",
                  wrappingIndent: "indent",
                  lineNumbers: "on",
                  scrollBeyondLastLine: false,
                  automaticLayout: true,
                }}
              />
            </div> : <div className="min-h-0 flex-1 overflow-y-auto p-4">
              {activeMode ? <DynamicForm key={toolType} fields={extraFields} value={options} onChange={setOptions} /> : <p className="empty">{msg("请先选择数据源和工具类型")}</p>}
            </div>}
            {commandMode && <p className="border-t px-3 py-2 text-xs text-muted-foreground">
              {msg("例：")}<code>{'[["GET", "$key"]]'}</code>{msg("，在输入参数中定义")} <code>key</code>{msg("。")}
            </p>}
            {linkable && (!!parsed.items.length || !!params.length || !!parsed.warning) && <div className="sql-bindings">
              <div>
                {parsed.warning ? <span role="status">{parsed.warning}</span> : <>

                  {parsed.items.map(slot => <Button variant="ghost" size="sm" key={slot.index}
                    title={msg("定位第 {0} 个参数", slot.index)} data-bound={!!bound(slot)?.name.trim()} onClick={() => selectSlot(slot)}>
                    {slot.marker} → {bound(slot)?.name || msg("待绑定")}
                  </Button>)}
                  {params.length > parsed.items.length && <span>{msg("参数多于占位符，请核对")}</span>}
                </>}
              </div>
              {!parsed.warning && (needsConversion || missing.length > 0) &&
                <Button size="sm" variant="secondary" onClick={syncParams}>
                  {needsConversion ? msg("转换并同步") : msg("补齐 {0} 个参数", missing.length)}
                </Button>}
            </div>}
          </Card>

          {debugOpen && <>
          <Splitter axis="bottom" label={msg("调试面板高度")} value={height} min={30} max={56} change={setHeight} />
          <Card ref={debugPane} role="region" aria-label={msg("调试面板")} className="tool-debug flex min-h-0 flex-col overflow-hidden p-0" style={{ height: height + "%" }}
            onKeyDown={e => { if (e.key === "Escape" && !e.defaultPrevented) closeDebug(); }}>
            <Tabs value={debugTab} onValueChange={setDebugTab} className="flex h-full min-h-0 flex-col gap-0">
              <div className="flex items-center justify-between border-b px-3 py-1.5">
                <TabsList variant="line">
                  <TabsTrigger value="args">{msg("调用参数")}</TabsTrigger>
                  <TabsTrigger value="table" className="text-xs">
                    {msg("结果表格")}
                  </TabsTrigger>
                  <TabsTrigger value="json" className="text-xs">
                    {msg("原始 JSON")}
                  </TabsTrigger>
                </TabsList>
                <div className="flex items-center gap-1">
                {debugOutput && requestKey !== lastRequest.current ? <span className="text-xs text-muted-foreground">{msg("上次结果")}</span> : debugOutput?.durationMs !== undefined && (
                  <Badge variant="secondary" className="tabular-nums">
                    {msg("耗时")} <span className="mx-1 font-mono">{debugOutput.durationMs}</span> ms
                  </Badge>
                )}
                <Button className="run-tool" size="sm" title={msg("执行当前草稿 · Ctrl + Enter")} disabled={debugMut.isPending || !activeMode}
                  onClick={() => debugMut.mutate()}><Play />{debugMut.isPending ? msg("执行中…") : msg("运行调试")}</Button>
                <Button size="icon-sm" variant="ghost" aria-label={msg("关闭调试")} title={msg("关闭调试 · Esc")} onClick={closeDebug}><X /></Button>
                </div>
              </div>
              <TabsContent value="args" className="mt-0 min-h-0 flex-1 overflow-auto p-4">
                <div className="mb-3 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                  <code className="text-foreground">{sourceName}</code>
                  <span>{msg("将使用真实数据源执行当前草稿，调试值不会随工具保存。")}</span>
                </div>
                {linkable && (needsConversion || missing.length > 0) && <p className="mb-2 text-sm text-destructive">{msg("请先在编辑器下方同步参数。")}</p>}
                {(!linkable || params.length > 0 || debugArgs !== "{}" || extraFields.some(f => /template/i.test(f.name) && options[f.name] != null))
                  ? <Arguments fields={params} raw={debugArgs} setRaw={setDebugArgs} />
                  : <p className="text-sm">{msg("无需填写参数，点击「运行调试」或按 Ctrl + Enter 执行。")}</p>}
              </TabsContent>
              <TabsContent value="table" className="mt-0 min-h-0 flex-1 overflow-auto p-2">
                {!debugOutput ? (
                  <p className="p-2 text-xs text-muted-foreground">
                    {debugMut.isPending ? msg("正在执行…") : msg("尚未运行。请先核对调用参数，再运行调试。")}
                  </p>
                ) : !debugOutput.ok ? (
                  <Alert variant="destructive">
                    <AlertDescription className="font-mono text-xs">{debugOutput.error}</AlertDescription>
                  </Alert>
                ) : (
                  <ToolResult result={debugOutput.result} />
                )}
              </TabsContent>
              <TabsContent value="json" className="mt-0 min-h-0 flex-1 overflow-auto p-3">
                <pre className="font-mono text-xs">
                  {debugOutput ? JSON.stringify(debugOutput, null, 2) : msg("暂无调试输出")}
                </pre>
              </TabsContent>
            </Tabs>
          </Card>
          </>}
        </div>

        {/* 右栏：工具元数据、参数与 App 绑定 */}
        <Card className="col-span-3 flex min-h-0 flex-col p-0 overflow-hidden">
          <h2 className="pane-heading border-b">{msg("工具配置")}</h2>
          <ScrollArea className="pane-body">
            <div className="space-y-3.5 text-xs">
              <div className="space-y-1.5">
                <Label htmlFor="tool-name" className="text-xs">{msg("工具名称")}</Label>
                <Input
                  id="tool-name" disabled={!!savedName || saveMut.isPending}
                  placeholder={msg("例如 list_orders")}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>



              {dynamic && <p className="text-xs text-amber-600">{msg("调用方可传入任意语句，建议绑定只读连接。编辑区的内容只用于本次调试。")}</p>}
              {queryKey && sqlHint && params.length > 0 && <p className="text-xs text-muted-foreground">{sqlHint}</p>}
              {code && extraFields.length > 0 && <DynamicForm key={toolType} fields={extraFields} value={options} onChange={setOptions}/>}

              <div className="space-y-1.5">
                <Label htmlFor="tool-desc" className="text-xs">{msg("工具描述（供大模型理解）")}</Label>
                <Textarea
                  id="tool-desc"
                  rows={2}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  className="text-xs"
                />
              </div>

              <div className="space-y-1.5">
                <Label className="text-xs">{msg("绑定 MCP App（可选）")}</Label>
                <Select value={uiResourceName} onValueChange={setUiResourceName}>
                  <SelectTrigger aria-label={msg("绑定 MCP App")} className="h-8 w-full text-xs">
                    <SelectValue placeholder={msg("不绑定界面")} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__none__">{msg("不绑定界面")}</SelectItem>
                    {(apps.data ?? []).map((a) => (
                      <SelectItem key={a.id} value={a.name}>
                        {a.name} ({a.uri})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {acceptsParams && <div className="space-y-2 border-t pt-3">
                <div className="flex items-center justify-between">
                  <Label className="text-xs">{msg("输入参数 (")}{params.length})</Label>
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 text-xs"
                    onClick={() =>
                      setParams([...params, { name: "", type: "string", description: "" }])
                    }
                  >
                    {msg("+ 添加参数")}
                  </Button>
                </div>
                {linkable && mismatch && <p className="text-xs text-muted-foreground" role="status">{msg("识别到 {0} 个绑定位置，已配置 {1} 个参数。", parsed.items.length, params.length)}</p>}
                {params.map((p, idx) => (
                  <div key={idx} className="sql-parameter">
                    {linkable && <code>{parsed.items.find(slot => bound(slot) === p)?.marker ?? msg("未匹配")} {msg("· 参数")} {idx + 1}</code>}
                    <div className="flex items-center gap-1">
                      <Input
                        value={p.name}
                        aria-label={msg("参数名 ") + (idx + 1)} placeholder={msg("参数名")}
                        className="h-7 font-mono text-xs"
                        onChange={(e) => {
                          const next = [...params];
                          next[idx] = { ...p, name: e.target.value };
                          updateParams(next);
                        }}
                      />
                      <Select
                        value={p.type}
                        onValueChange={(val) => {
                          const next = [...params];
                          next[idx] = { ...p, type: val };
                          setParams(next);
                        }}
                      >
                        <SelectTrigger aria-label={msg("参数类型 ") + (idx + 1)} className="h-7 w-24 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="string">string</SelectItem>
                          <SelectItem value="integer">integer</SelectItem>
                          <SelectItem value="float">float</SelectItem>
                          <SelectItem value="boolean">boolean</SelectItem>
                        </SelectContent>
                      </Select>
                      <Button
                        size="icon"
                        variant="ghost"
                        className="size-7 shrink-0"
                        aria-label={msg("删除参数 ") + (idx + 1)} onClick={() => updateParams(params.filter((_, i) => i !== idx))}
                      >
                        <Trash2 className="size-3 text-destructive" />
                      </Button>
                    </div>
                    <Input
                      value={p.description}
                      aria-label={msg("参数说明 ") + (idx + 1)} placeholder={msg("参数说明")}
                      className="h-7 text-xs"
                      onChange={(e) => {
                        const next = [...params];
                        next[idx] = { ...p, description: e.target.value };
                        setParams(next);
                      }}
                    />
                  </div>
                ))}
              </div>}

              <section className="space-y-2 border-t pt-3 text-xs" aria-label={msg("输出字段")}>
                <div className="flex items-center justify-between gap-2">
                  <h3 className="font-medium">{msg("输出字段")}{output?.fields.length ? " (" + output.fields.length + ")" : ""}</h3>
                  {output && requestKey !== lastRequest.current && <span className="text-muted-foreground">{msg("上次结果 · 请重新调试")}</span>}
                </div>
                {!!output?.fields.length && <dl className="divide-y">
                  {output.fields.map(field => <div key={field.name} className="flex items-baseline justify-between gap-2 py-1.5 font-mono">
                    <dt className="min-w-0 break-all">{field.name || msg("（空字段名）")}</dt>
                    <dd className="max-w-[55%] text-right text-muted-foreground">{field.type}</dd>
                  </div>)}
                </dl>}
                <p className="leading-5 text-muted-foreground">{output?.note ?? (debugMut.isPending ? msg("正在读取调试结果…") :
                  debugOutput ? msg("调试失败，未获取输出字段。") : msg("运行调试后，根据返回数据展示字段名和类型。"))}</p>
              </section>
            </div>
          </ScrollArea>
        </Card>
      </Workbench>
    </div>
  );
}
