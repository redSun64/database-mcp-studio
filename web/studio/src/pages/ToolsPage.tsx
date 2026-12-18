import { msg, locale } from "@/lib/i18n";
import { englishSchemas } from "@/lib/schema-labels";
import { Arguments, parseArgs } from "@/components/Arguments";
import { useDraft } from "@/hooks/use-draft";
import { Filter, matches } from "@/components/Filter";
import { outputFields } from "@/lib/output-fields";
import { bindings, type Binding } from "@/lib/sql-bindings";
import { useEffect, useMemo, useRef, useState } from "react";
import type { OnMount } from "@monaco-editor/react";
import { EDITOR_THEME, Editor } from "@/components/Workbench";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { SourceIcon } from "@/components/SourcePicker";
import { DynamicForm, formConfig } from "@/components/DynamicForm";
import type { SourceItem, ToolItem, TypeDescriptor } from "@toolbox-studio/shared";
import {
  Copy,
  Crosshair,
  Lock,
  Pencil,
  Play,
  PlayCircle,
  Plus,
  Save,
  Trash2,
  Wrench,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Disclosure } from "@/components/Disclosure";
import { useConfirm } from "@/components/ConfirmProvider";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { ToolResult } from "@/components/ToolResult";
import { api } from "@/lib/api";
import { copyText } from "@/lib/workspace";
import {
  debugFields,
  mergeTemplateFields,
  querySQL,
  templateConfig,
  templateFields,
  type ToolParam,
} from "@/lib/tool-inputs";

const DIALECT_HINTS: Record<string, string> = {
  get sqlite() { return msg("使用 ?1 或 ? 按顺序绑定。:name 需先转为编号。"); },
  get postgres() { return msg("占位符使用 $1, $2 ...（按参数列表顺序绑定）。"); },
  get mysql() { return msg("占位符使用 ?（按参数列表顺序绑定）。"); },
  get clickhouse() { return msg("请按语句中的参数顺序配置输入参数。"); },
  get mssql() { return msg("占位符使用 @p1, @p2 或 @param_name。"); },
};

// Product protocol adaptation: products reusing MySQL/PostgreSQL protocol use
// that protocol's placeholder syntax without special-casing the page per product.
const SQL_DIALECTS: Record<string, string> = {
  mysql: "mysql", mariadb: "mysql", starrocks: "mysql", doris: "mysql", tidb: "mysql", oceanbase: "mysql", singlestore: "mysql", mindsdb: "mysql",
  postgres: "postgres", cockroachdb: "postgres", yugabytedb: "postgres",
  sqlite: "sqlite", clickhouse: "clickhouse", mssql: "mssql", jdbc: "mysql",
};
function sqlDialectFor(sourceType: string) {
  return SQL_DIALECTS[sourceType] ?? sourceType;
}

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

// Must stay aligned with catalog.OperationForToolType on the server.
function toolOperation(type: string) {
  if (type === "redis" || type === "valkey" || type === "http") return "operate";
  if (type.startsWith("mongodb-")) {
    return ["mongodb-find", "mongodb-find-one", "mongodb-aggregate"].includes(type) ? "query" : "operate";
  }
  if (type.includes("execute")) return "execute";
  return "query";
}

function modesForSource(modeList: TypeDescriptor[], sourceType: string, source?: { effectiveOperations?: string[] }) {
  const allowed = source?.effectiveOperations;
  return modeList.filter((m) => m.sourceType === sourceType && (!allowed || allowed.includes(toolOperation(m.type))));
}

function toolParamTotal(tool: ToolItem) {
  try {
    const config = JSON.parse(tool.configJson || "{}") as {
      parameters?: unknown[];
      templateParameters?: unknown[];
    };
    return (config.parameters?.length ?? 0) + (config.templateParameters?.length ?? 0);
  } catch {
    return 0;
  }
}

function parseAuthRequired(tool?: ToolItem): string[] {
  if (!tool?.authRequiredJson) return [];
  try {
    const arr = JSON.parse(tool.authRequiredJson);
    return Array.isArray(arr) ? arr.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function yamlScalar(val: unknown): string {
  if (typeof val === "number" || typeof val === "boolean") return String(val);
  return JSON.stringify(String(val ?? ""));
}

function buildToolYamlPreview(opts: {
  name: string;
  type: string;
  sourceName: string;
  description: string;
  uiResourceName: string;
  authRequired: string[];
  parameters: ToolParam[];
  templateParameters: ToolParam[];
  statement: string;
}): string {
  const lines: string[] = [];
  lines.push(`${opts.name || "my_tool"}:`);
  lines.push(`  kind: ${opts.type || "sql"}`);
  if (opts.sourceName) lines.push(`  source: ${opts.sourceName}`);
  lines.push(`  description: ${yamlScalar(opts.description)}`);
  if (opts.uiResourceName) {
    lines.push(`  ui:`);
    lines.push(`    resource: ${opts.uiResourceName}`);
  }
  if (opts.authRequired.length > 0) {
    lines.push(`  authRequired: [${opts.authRequired.join(", ")}]`);
  }
  if (opts.parameters.length > 0) {
    lines.push(`  parameters:`);
    for (const p of opts.parameters) {
      lines.push(`    - name: ${p.name || "param"}`);
      lines.push(`      type: ${p.type}`);
      if (p.description) lines.push(`      description: ${yamlScalar(p.description)}`);
      if (p.default != null && p.default !== "") lines.push(`      default: ${yamlScalar(p.default)}`);
    }
  }
  if (opts.templateParameters.length > 0) {
    lines.push(`  templateParameters:`);
    for (const tp of opts.templateParameters) {
      lines.push(`    - name: ${tp.name}`);
      lines.push(`      type: ${tp.type}`);
      if (tp.default != null && tp.default !== "") lines.push(`      default: ${yamlScalar(tp.default)}`);
    }
  }
  if (opts.statement.trim()) {
    lines.push(`  statement: |`);
    for (const l of opts.statement.split("\n")) {
      lines.push(`    ${l}`);
    }
  }
  return lines.join("\n");
}

export interface ToolsPageProps {
  tenant: string;
  dark: boolean;
  item?: ToolItem;
  isNew?: boolean;
  pendingToolNames?: ReadonlySet<string>;
  initialSourceFilter?: string;
  onClearSourceFilter?: () => void;
  initialDraft?: { sourceName: string; sql: string } | null;
  onClearInitialDraft?: () => void;
  onSelectTool?: (id: string) => void;
}

export function ToolsPage({
  tenant,
  dark,
  item,
  isNew,
  pendingToolNames,
  initialSourceFilter,
  onClearSourceFilter,
  initialDraft,
  onClearInitialDraft,
  onSelectTool,
}: ToolsPageProps) {
  const schemas = useQuery({
    queryKey: ["schemas"],
    queryFn: api.getSchemas,
    select: locale === "en" ? englishSchemas : undefined,
  });
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });
  const tools = useQuery({ queryKey: ["tools", tenant], queryFn: () => api.listTools(tenant) });

  const [mobilePane, setMobilePane] = useState<"list" | "editor">("editor");
  const [toolFilter, setToolFilter] = useState("");
  const [toolSourceFilter, setToolSourceFilter] = useState(initialSourceFilter || "ALL");

  useEffect(() => {
    if (initialSourceFilter) {
      setToolSourceFilter(initialSourceFilter);
      onClearSourceFilter?.();
    }
  }, [initialSourceFilter, onClearSourceFilter]);

  const allTools = tools.data ?? [];
  const visibleTools = allTools.filter(
    (t) =>
      (toolSourceFilter === "ALL" || t.sourceName === toolSourceFilter) &&
      matches(toolFilter, t.name, t.description, t.type, t.sourceName),
  );

  const activeTool = isNew ? undefined : item ?? visibleTools[0] ?? allTools[0];
  const editorKey = isNew ? "new" : activeTool?.id ?? "new";

  return (
    <div className="tools-studio flex h-[calc(100dvh-5.5rem)] min-h-[620px] flex-col gap-3">
      {/* Mobile / Tablet Pane Switcher */}
      <div className="flex items-center gap-1.5 lg:hidden" role="tablist" aria-label={msg("工作区布局")}>
        <Button
          size="sm"
          variant={mobilePane === "list" ? "secondary" : "outline"}
          className="flex-1"
          onClick={() => setMobilePane("list")}
        >
          {msg("工具列表")} ({visibleTools.length})
        </Button>
        <Button
          size="sm"
          variant={mobilePane === "editor" ? "secondary" : "outline"}
          className="flex-1"
          onClick={() => setMobilePane("editor")}
        >
          {msg("编辑")}
        </Button>
      </div>

      {/* 2-Pane IDE Grid; live playground opens in a right drawer on demand */}
      <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 lg:grid-cols-[210px_minmax(0,1fr)] xl:grid-cols-[220px_minmax(0,1fr)] 2xl:grid-cols-[250px_minmax(0,1fr)]">
        {/* Left Column: Tools List */}
        <Card
          className={
            "min-h-0 min-w-0 flex-col gap-0 overflow-hidden p-0 " +
            (mobilePane === "list" ? "flex" : "hidden lg:flex")
          }
        >
          <div className="flex items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2.5">
            <span className="text-xs font-semibold text-foreground">
              {msg("工具列表")} ({visibleTools.length})
            </span>
            <Button
              size="xs"
              onClick={() => {
                onSelectTool?.("new");
                setMobilePane("editor");
              }}
            >
              <Plus className="size-3" />
              {msg("新建")}
            </Button>
          </div>

          <div className="flex min-h-0 flex-1 flex-col">
            <div className="space-y-2 border-b p-2.5">
              <Filter
                value={toolFilter}
                change={setToolFilter}
                label={msg("筛选 Tool 名称或描述...")}
                empty={false}
              />
              <Select value={toolSourceFilter} onValueChange={setToolSourceFilter}>
                <SelectTrigger aria-label={msg("数据源")} className="h-8 w-full text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">{msg("全部数据源")}</SelectItem>
                  {(sources.data ?? []).map((s) => (
                    <SelectItem key={s.id} value={s.name}>
                      {s.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <ScrollArea className="min-h-0 flex-1">
              <div className="divide-y divide-border/50 p-1.5">
                {tools.isPending ? (
                  <p className="p-6 text-center text-xs text-muted-foreground">{msg("正在加载工具…")}</p>
                ) : visibleTools.length === 0 ? (
                  <div className="space-y-2 p-6 text-center text-xs text-muted-foreground">
                    <p>{msg("无匹配工具")}</p>
                    {allTools.length === 0 && (
                      <Button size="xs" variant="outline" onClick={() => onSelectTool?.("new")}>
                        <Plus className="size-3" />
                        {msg("新建工具")}
                      </Button>
                    )}
                  </div>
                ) : (
                  visibleTools.map((t) => {
                    const active = !isNew && activeTool?.id === t.id;
                    const src = sources.data?.find((s) => s.name === t.sourceName);
                    const hasAuth = parseAuthRequired(t).length > 0;
                    const hasPending = pendingToolNames?.has(t.name);
                    return (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => {
                          onSelectTool?.(t.id);
                          setMobilePane("editor");
                        }}
                        className={
                          "block w-full min-w-0 rounded-lg p-2.5 text-left transition " +
                          (active
                            ? "bg-secondary text-secondary-foreground ring-1 ring-primary/25"
                            : "hover:bg-muted/60")
                        }
                      >
                        <div className="flex items-center justify-between gap-1.5">
                          <span
                            className={
                              "truncate text-xs font-medium " +
                              (active ? "text-primary" : "text-foreground")
                            }
                          >
                            {t.name}
                          </span>
                          <div className="flex shrink-0 items-center gap-1">
                            {hasPending && (
                              <span
                                className="size-1.5 rounded-full bg-amber-500"
                                title={msg("待发布变更")}
                              />
                            )}
                            {hasAuth && <Lock className="size-3 text-emerald-500" />}
                          </div>
                        </div>
                        <div className="mt-1.5 flex items-center gap-1.5 text-2xs text-muted-foreground">
                          {src && <SourceIcon type={src.type} />}
                          <span className="truncate rounded bg-muted px-1.5 py-0.5 text-3xs font-medium text-foreground/75">
                            {t.sourceName}
                          </span>
                          <span className="shrink-0">{msg("{0} 参数", toolParamTotal(t))}</span>
                        </div>
                      </button>
                    );
                  })
                )}
              </div>
            </ScrollArea>
          </div>
        </Card>

        {/* Center + Right Columns */}
        <ToolStudioEditor
          key={editorKey}
          tenant={tenant}
          dark={dark}
          item={activeTool}
          sources={sources.data ?? []}
          sourcesReady={sources.isSuccess}
          tools={allTools}
          schemas={schemas.data}
          schemasSuccess={schemas.isSuccess}
          initialDraft={initialDraft}
          onClearInitialDraft={onClearInitialDraft}
          onSaved={(savedId) => onSelectTool?.(savedId)}
          onDeleted={() => onSelectTool?.("")}
          mobilePane={mobilePane}
        />
      </div>
    </div>
  );
}

interface ToolStudioEditorProps {
  tenant: string;
  dark: boolean;
  item?: ToolItem;
  sources: SourceItem[];
  sourcesReady: boolean;
  tools: ToolItem[];
  schemas?: { tools: TypeDescriptor[] };
  schemasSuccess: boolean;
  initialDraft?: { sourceName: string; sql: string } | null;
  onClearInitialDraft?: () => void;
  onSaved: (id: string) => void;
  onDeleted: () => void;
  mobilePane: "list" | "editor";
}

function ToolStudioEditor({
  tenant,
  dark,
  item,
  sources,
  sourcesReady,
  tools,
  schemas,
  schemasSuccess,
  initialDraft,
  onClearInitialDraft,
  onSaved,
  onDeleted,
  mobilePane,
}: ToolStudioEditorProps) {
  const ask = useConfirm();
  const qc = useQueryClient();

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
  const [statement, setStatement] = useState<string>(initial.statement ?? initial.query ?? "");
  const [params, setParams] = useState<ToolParam[]>(initial.parameters ?? []);
  const uiResourceName = item?.uiResourceName ?? "";
  const [authRequiredText, setAuthRequiredText] = useState(() => parseAuthRequired(item).join(", "));
  const [editingParam, setEditingParam] = useState<{
    kind: "param" | "template";
    index: number;
    draft: ToolParam;
    defaultText: string;
    newAllowed: string;
    unreferenced?: boolean;
  } | null>(null);
  const [playgroundOpen, setPlaygroundOpen] = useState(false);
  const [debugArgs, setDebugArgs] = useState("{}");
  const [debugTab, setDebugTab] = useState<"table" | "json" | "sql">("table");
  const [debugOutput, setDebugOutput] = useState<{
    ok: boolean;
    durationMs?: number;
    result?: unknown;
    error?: string;
  } | null>(null);

  const editorRef = useRef<Parameters<OnMount>[0] | null>(null);

  const selectedSource = sources.find((s) => s.name === sourceName);
  const sourceType = selectedSource?.type ?? "";
  const allToolModes = schemas?.tools ?? [];
  const matchingModes = modesForSource(allToolModes, sourceType, selectedSource);
  const activeMode = allToolModes.find((m) => m.type === toolType);
  const fields = activeMode?.fields ?? [];
  const acceptsParams = fields.some((f) => f.name === "parameters");
  const acceptsTemplates = fields.some((f) => f.name === "templateParameters");
  const configuredTemplates: ToolParam[] =
    acceptsTemplates && Array.isArray(options.templateParameters)
      ? (options.templateParameters as ToolParam[])
      : [];
  const sqlTemplateNames = useMemo(() => new Set(templateFields(statement)), [statement]);
  const templates: ToolParam[] = acceptsTemplates
    ? mergeTemplateFields(statement, configuredTemplates)
    : [];
  const inputs = debugFields(templates, params);
  const renderedSQL = debugOutput?.ok ? querySQL(debugOutput.result) : "";
  const queryKey = fields.find((f) => ["statement", "query"].includes(f.name))?.name;
  const dynamic = toolType.includes("-execute-");
  const lang = toolType.split("-").at(-1) ?? "";
  const commandMode = fields.some((f) => f.name === "commands" && f.type === "array");
  const code = dynamic || !!queryKey || commandMode;
  const extraFields = fields.filter(
    (f) =>
      !["parameters", "templateParameters", "statement", "query"].includes(f.name) &&
      !(commandMode && f.name === "commands"),
  );
  const editorValue = commandMode
    ? typeof options.commands === "string"
      ? options.commands
      : JSON.stringify(options.commands ?? [], null, 2)
    : statement;
  const sqlMode = lang === "sql" && code;
  const dialect = sqlDialectFor(sourceType);
  const linkable =
    sqlMode &&
    acceptsParams &&
    !dynamic &&
    Object.prototype.hasOwnProperty.call(SQL_DIALECTS, sourceType);
  const parsed = useMemo(
    () => bindings(linkable ? statement : "", dialect),
    [linkable, statement, dialect, locale],
  );
  const needsConversion = linkable && parsed.converted !== statement;
  const bound = (slot: Binding) =>
    slot.named ? params.find((p) => p.name === slot.name) : params[slot.index - 1];
  const missing = parsed.items.filter((b) => !bound(b)?.name.trim());
  const sqlHint = DIALECT_HINTS[sourceType] ?? DIALECT_HINTS[dialect];

  function replaceSql(next: string) {
    if (next === statement) return;
    const editor = editorRef.current;
    const model = editor?.getModel();
    if (!editor || !model) {
      setStatement(next);
      return;
    }
    editor.pushUndoStop();
    editor.executeEdits("studio.sql", [{ range: model.getFullModelRange(), text: next }]);
    editor.pushUndoStop();
    editor.focus();
  }

  function selectSlot(slot: Binding) {
    const param = bound(slot);
    if (param) {
      const idx = params.indexOf(param);
      const row = document.getElementById("param-row-" + idx);
      row?.scrollIntoView({ block: "nearest", behavior: "smooth" });
    }
    const editor = editorRef.current;
    const model = editor?.getModel();
    if (!editor || !model) return;
    const pos = model.getPositionAt(slot.start);
    editor.setSelection({
      startLineNumber: pos.lineNumber,
      startColumn: pos.column,
      endLineNumber: pos.lineNumber,
      endColumn: pos.column + slot.marker.length,
    });
    editor.revealPositionInCenterIfOutsideViewport(pos);
    editor.focus();
  }

  function locateTemplateInSql(tplName: string) {
    const editor = editorRef.current;
    const model = editor?.getModel();
    if (!editor || !model) return;
    const escaped = tplName.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const re = new RegExp(`\\{\\{[^}]*\\.${escaped}\\b[^}]*\\}\\}`);
    const match = re.exec(statement);
    const start = match ? match.index : statement.indexOf("." + tplName);
    if (start < 0) return;
    const len = match ? match[0].length : tplName.length + 1;
    const pos = model.getPositionAt(start);
    const endPos = model.getPositionAt(start + len);
    editor.setSelection({
      startLineNumber: pos.lineNumber,
      startColumn: pos.column,
      endLineNumber: endPos.lineNumber,
      endColumn: endPos.column,
    });
    editor.revealPositionInCenterIfOutsideViewport(pos);
    editor.focus();
  }

  function openParamEdit(
    kind: "param" | "template",
    index: number,
    source: ToolParam,
    unreferenced = false,
  ) {
    setEditingParam({
      kind,
      index,
      draft: {
        ...source,
        allowedValues: source.allowedValues ? [...source.allowedValues] : [],
      },
      defaultText: source.default == null ? "" : String(source.default),
      newAllowed: "",
      unreferenced,
    });
  }

  function applyParamEdit() {
    if (!editingParam) return;
    const { kind, index, draft: edited, defaultText } = editingParam;
    const nextName = edited.name.trim();
    if (!nextName) {
      toast.error(msg("参数名不能为空"));
      return;
    }
    const rawDef = defaultText;
    const coercedDefault =
      rawDef === ""
        ? undefined
        : edited.type === "integer" || edited.type === "float"
          ? Number.isFinite(Number(rawDef))
            ? Number(rawDef)
            : rawDef
          : edited.type === "boolean"
            ? rawDef === "true"
              ? true
              : rawDef === "false"
                ? false
                : rawDef
            : rawDef;

    const updated: ToolParam = {
      ...edited,
      name: nextName,
      description: edited.description ?? "",
      default: coercedDefault,
    };

    if (kind === "param") {
      const oldName = params[index]?.name;
      if (oldName && oldName !== nextName) {
        try {
          const values = parseArgs(debugArgs);
          if (Object.hasOwn(values, oldName) && !Object.hasOwn(values, nextName)) {
            setDebugArgs(
              JSON.stringify(
                {
                  ...Object.fromEntries(Object.entries(values).filter(([k]) => k !== oldName)),
                  [nextName]: values[oldName],
                },
                null,
                2,
              ),
            );
          }
        } catch {
          /* keep raw JSON */
        }
      }
      setParams(params.map((item, i) => (i === index ? updated : item)));
    } else {
      const cleanedAllowed = (updated.allowedValues ?? [])
        .map((v) => String(v).trim())
        .filter(Boolean);
      const nextTpl: ToolParam = {
        ...updated,
        allowedValues: cleanedAllowed.length ? cleanedAllowed : undefined,
      };
      setOptions({
        ...options,
        templateParameters: templates.map((item, i) => (i === index ? nextTpl : item)),
      });
    }
    setEditingParam(null);
  }

  function syncParams() {
    if (parsed.warning) return;
    const next = [...params];
    const used = new Set([...params, ...templates].map((p) => p.name));
    for (const slot of parsed.items) {
      const idx = slot.named ? next.findIndex((p) => p.name === slot.name) : slot.index - 1;
      if (next[idx]?.name.trim()) continue;
      let pName = slot.name;
      for (let n = 2; used.has(pName); n++) pName = slot.name + "_" + n;
      used.add(pName);
      if (next[idx]) next[idx] = { ...next[idx], name: pName };
      else next.push({ name: pName, type: "string", description: pName });
    }
    if (needsConversion) {
      const converted = bindings(
        statement,
        dialect,
        next.map((p) => p.name),
      );
      replaceSql(converted.converted);
    }
    setParams(next);
    toast.success(msg("已同步参数，请核对参数类型"), { id: "sql-params" });
  }

  const draft = useDraft(
    JSON.stringify([
      name,
      sourceName,
      toolType,
      description,
      statement,
      options,
      params,
      authRequiredText,
    ]),
  );

  // Switch tool mode freely without wiping existing SQL or parameter definitions.
  function switchMode(mode: TypeDescriptor, text?: string) {
    setToolType(mode.type);
    setOptions((prev) => ({ ...defaults(mode), ...prev }));
    if (text) {
      setStatement(text);
    } else if (!statement.trim()) {
      setStatement(sample(mode.type));
    }
    setDebugTab("table");
    setDebugOutput(null);
  }

  useEffect(() => {
    if (item || sourceName || !schemas || !sources.length) return;
    const first = initialDraft
      ? sources.find((s) => s.name === initialDraft.sourceName)
      : sources[0];
    const mode = first ? modesForSource(schemas.tools, first.type, first)[0] : undefined;
    if (!first || !mode) return;
    if (!draft.dirty && !initialDraft?.sql) draft.replace();
    setSourceName(first.name);
    switchMode(mode, initialDraft?.sql);
    onClearInitialDraft?.();
  }, [sources, schemas, sourceName, initialDraft, item]);

  const authRequiredList = useMemo(
    () =>
      authRequiredText
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean),
    [authRequiredText],
  );

  const buildConfig = () => {
    if (!activeMode) throw new Error(msg("请先选择工具类型"));
    if (needsConversion)
      throw new Error(msg("请在 SQL 下方点击「转换并同步」，将 SQLite 命名参数转为编号。"));
    const cfg = formConfig(extraFields, options);
    if (commandMode) {
      let commands: unknown;
      try {
        commands = JSON.parse(editorValue);
      } catch {
        throw new Error(msg("命令不是有效的 JSON，请检查引号和括号"));
      }
      if (
        !Array.isArray(commands) ||
        !commands.length ||
        commands.some(
          (cmd) =>
            !Array.isArray(cmd) ||
            !cmd.length ||
            cmd.some((part) => typeof part !== "string") ||
            !cmd[0].trim(),
        )
      )
        throw new Error(msg('每条命令请使用字符串数组，例如 [["GET", "$key"]]'));
      cfg.commands = commands;
    }
    if (queryKey) {
      if (!statement.trim()) throw new Error(msg("请填写查询语句"));
      cfg[queryKey] = statement;
    }
    const normalized = templateConfig(templates, params);
    if (acceptsTemplates && templates.length) cfg.templateParameters = normalized;
    else if (acceptsTemplates) delete cfg.templateParameters;
    if (acceptsParams && params.length) cfg.parameters = params;
    else if (acceptsParams) delete cfg.parameters;
    return cfg;
  };

  const [version, setVersion] = useState(item?.updatedAt ?? "new");
  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      if (!name.trim()) throw new Error(msg("请先填写工具名称"));
      if (!savedName && tools.some((t) => t.name === name.trim()))
        throw new Error(msg("工具名称已存在，请使用其他名称"));
      return api.upsertTool(tenant, version, {
        name: name.trim(),
        type: toolType,
        sourceName,
        description,
        config: buildConfig(),
        uiResourceName,
        authRequired: authRequiredList,
        enabled: item?.enabled ?? true,
      });
    },
    onSuccess: (savedTool, __, saved) => {
      setSavedName(savedTool.name);
      setVersion(savedTool.updatedAt ?? "new");
      draft.saved(saved);
      qc.invalidateQueries({ queryKey: ["tools", tenant] });
      toast.success(msg("工具「{0}」已保存", savedTool.name));
      onSaved(savedTool.id);
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const deleteMut = useMutation({
    mutationFn: () => api.deleteTool(tenant, savedName!),
    onSuccess: async () => {
      draft.replace();
      await qc.invalidateQueries({ queryKey: ["tools", tenant] });
      toast.success(msg("已从工作区移除"));
      onDeleted();
    },
    onError: (err: Error) => toast.error(msg("删除失败：{0}", err.message)),
  });

  const lastRequest = useRef("");
  const requestKey = JSON.stringify([sourceName, toolType, statement, params, options, debugArgs]);
  const output = useMemo(
    () => (debugOutput?.ok ? outputFields(debugOutput.result) : null),
    [debugOutput, locale],
  );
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
      else toast.success(msg("测试执行成功 ({0} ms)", res.durationMs ?? 0));
    },
    onError: (err: Error) => {
      setDebugOutput({ ok: false, error: err.message });
      toast.error(msg("执行错误：{0}", err.message));
    },
  });

  function runTool() {
    if (!activeMode || !sourceName || debugMut.isPending) return;
    if (linkable && (needsConversion || missing.length > 0)) {
      toast.error(msg("SQL 占位符尚未与参数对齐，请先同步后再试运行。"));
      return;
    }
    debugMut.mutate();
  }

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (
        !(event.ctrlKey || event.metaKey) ||
        event.isComposing ||
        document.querySelector('[role="dialog"],[role="alertdialog"]')
      )
        return;
      if (event.key.toLowerCase() === "s") {
        event.preventDefault();
        if (!saveMut.isPending && sourceName && activeMode) {
          if (!name.trim()) {
            document.getElementById("tool-name-inline")?.focus();
            toast.error(msg("请先填写工具名称"));
            return;
          }
          saveMut.mutate();
        }
      } else if (event.key === "Enter") {
        event.preventDefault();
        if (!event.repeat) runTool();
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });

  const descClear = description.trim().length >= 35;
  const yamlPreview = useMemo(
    () =>
      buildToolYamlPreview({
        name: name.trim() || "new_tool",
        type: toolType,
        sourceName,
        description,
        uiResourceName,
        authRequired: authRequiredList,
        parameters: params,
        templateParameters: templates,
        statement,
      }),
    [
      name,
      toolType,
      sourceName,
      description,
      uiResourceName,
      authRequiredList,
      params,
      templates,
      statement,
    ],
  );

  return (
    <>
      {/* Center Column: Metadata & SQL Editor */}
      <Card
        className={
          "min-h-0 min-w-0 flex-col gap-0 overflow-hidden p-0 " +
          (mobilePane === "editor" ? "flex" : "hidden lg:flex")
        }
      >
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-4 py-2.5">
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <Badge variant="secondary" className="shrink-0 text-2xs">
              {toolType || sourceType || msg("新建")}
            </Badge>
            {savedName ? (
              <span className="truncate text-sm font-semibold" title={savedName}>
                {savedName}
              </span>
            ) : (
              <Input
                id="tool-name-inline"
                required
                aria-label={msg("工具名称")}
                placeholder={msg("输入工具名称（例如 list_orders）")}
                value={name}
                disabled={saveMut.isPending}
                onChange={(e) => setName(e.target.value)}
                className="h-7 max-w-xs text-xs font-medium"
              />
            )}
            {draft.dirty && (
              <Badge variant="outline" className="shrink-0 text-3xs text-amber-600 dark:text-amber-400">
                {msg("未保存")}
              </Badge>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <Button
              variant="outline"
              size="sm"
              className="h-7 text-xs"
              onClick={() => setPlaygroundOpen(true)}
            >
              <PlayCircle className="size-3.5" />
              {msg("调试")}
            </Button>
            {savedName && (
              <Button
                variant="ghost"
                size="sm"
                className="h-7 text-xs text-destructive hover:text-destructive"
                disabled={deleteMut.isPending}
                onClick={async () => {
                  if (
                    await ask({
                      title: msg("删除 {0}？", savedName),
                      description: msg("将从当前工作区移除工具。线上服务在工作区发布前保持不变。"),
                      action: msg("确认删除"),
                    })
                  ) {
                    deleteMut.mutate();
                  }
                }}
              >
                <Trash2 className="size-3.5" />
              </Button>
            )}
            <Button
              size="sm"
              className="h-7 text-xs"
              disabled={saveMut.isPending || !activeMode}
              onClick={() => {
                if (!name.trim()) {
                  document.getElementById("tool-name-inline")?.focus();
                  toast.error(msg("请先填写工具名称"));
                  return;
                }
                saveMut.mutate();
              }}
            >
              <Save className="size-3.5" />
              {saveMut.isPending ? msg("保存中...") : msg("保存元数据")}
            </Button>
          </div>
        </div>

        <ScrollArea className="min-h-0 flex-1">
          <div className="min-w-0 space-y-5 p-4 text-xs">
            {/* Source & Read-Only MCP-App */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="min-w-0 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <Label className="text-xs">{msg("绑定数据源 (source)")}</Label>
                  {savedName && (
                    <span className="text-2xs text-muted-foreground">{msg("不可变更方言")}</span>
                  )}
                </div>
                {savedName ? (
                  <div
                    className="flex h-8 items-center justify-between gap-2 rounded-md border bg-muted/40 px-2.5 text-xs"
                    title={msg("不同数据源的 SQL 方言与占位符语法不同，已有工具不支持直接切换数据源。")}
                  >
                    <span className="flex min-w-0 items-center gap-1.5">
                      {selectedSource && <SourceIcon type={selectedSource.type} />}
                      <span className="truncate">{sourceName || "—"}</span>
                    </span>
                    <Badge variant="outline" className="shrink-0 text-3xs font-normal text-muted-foreground">
                      {msg("只读")}
                    </Badge>
                  </div>
                ) : (
                  <Select
                    value={sourceName}
                    disabled={debugMut.isPending || saveMut.isPending}
                    onValueChange={(value) => {
                      const nextSource = sources.find((s) => s.name === value);
                      const type = nextSource?.type;
                      const mode = nextSource ? modesForSource(allToolModes, nextSource.type, nextSource)[0] : undefined;
                      setSourceName(value);
                      if (mode && activeMode?.sourceType !== type) {
                        switchMode(mode);
                      }
                      setDebugOutput(null);
                    }}
                  >
                    <SelectTrigger aria-label={msg("关联数据源")} className="h-8 w-full text-xs">
                      <SelectValue placeholder={msg("选择数据源...")}>
                        {selectedSource && (
                          <span className="flex items-center gap-1.5 truncate">
                            <SourceIcon type={selectedSource.type} />
                            <span className="truncate">{selectedSource.name}</span>
                          </span>
                        )}
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      {sources.map((s) => (
                        <SelectItem key={s.id} value={s.name}>
                          <SourceIcon type={s.type} />
                          {s.name} ({s.type})
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </div>

              <div className="min-w-0 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <Label className="text-xs">{msg("MCP-App 资源")}</Label>
                  <a href="#yaml" className="text-2xs text-primary hover:underline">
                    {msg("在 YAML 配置中编辑 →")}
                  </a>
                </div>
                <div
                  className="flex h-8 items-center justify-between gap-2 rounded-md border bg-muted/40 px-2.5 text-xs"
                  title={msg("工具与界面的绑定统一在 YAML 的 ui.resource 中维护。")}
                >
                  {uiResourceName ? (
                    <Badge variant="secondary" className="truncate text-2xs">
                      {uiResourceName}
                    </Badge>
                  ) : (
                    <span className="truncate text-muted-foreground">{msg("未绑定界面")}</span>
                  )}
                  <Badge variant="outline" className="shrink-0 text-3xs font-normal text-muted-foreground">
                    {msg("只读")}
                  </Badge>
                </div>
              </div>
            </div>

            {!sources.length && sourcesReady && (
              <Alert>
                <AlertDescription className="flex items-center justify-between text-xs">
                  <span>{msg("当前工作区尚未配置数据源，请先创建数据源后再编排工具。")}</span>
                  <Button asChild variant="link" size="sm" className="h-auto p-0 text-xs">
                    <a href="#connections/new">{msg("先创建数据源 →")}</a>
                  </Button>
                </AlertDescription>
              </Alert>
            )}

            {!activeMode && toolType && schemasSuccess && (
              <Alert variant="destructive">
                <AlertDescription className="text-xs">
                  {msg("当前工具类型不可用，请检查关联数据源。")}
                </AlertDescription>
              </Alert>
            )}

            {/* Description with Semantic Quality Indicator */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="tool-desc" className="text-xs">
                  {msg("工具语义描述 (description · 决定 LLM 路由准确率)")}
                </Label>
                <Badge
                  variant={descClear ? "secondary" : "outline"}
                  className={
                    "text-3xs font-medium " +
                    (descClear
                      ? "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                      : "text-amber-600 dark:text-amber-400")
                  }
                >
                  {descClear ? msg("LLM 语义清晰") : msg("建议补充触发场景描述")}
                </Badge>
              </div>
              <Textarea
                id="tool-desc"
                rows={2}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder={msg("描述工具适用场景、关键筛选条件与返回结果，帮助大模型精准路由…")}
                className="text-xs leading-relaxed"
              />
            </div>

            {/* SQL / Command Editor or Dynamic Form */}
            {code ? (
              <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Label className="text-xs">
                    {commandMode
                      ? msg("命令模板 (commands)")
                      : msg("参数化 SQL 模板 (statement)")}
                  </Label>
                  {sqlMode && (
                    <span className="hidden text-2xs text-emerald-600 sm:inline dark:text-emerald-400">
                      {linkable
                        ? msg("✓ 仅允许参数绑定，结构性防 SQL 注入")
                        : sqlHint ?? ""}
                    </span>
                  )}
                </div>

                {dynamic && (
                  <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
                    {msg("调用方可传入任意语句，建议绑定只读连接。编辑区的内容只用于本次调试。")}
                  </p>
                )}

                <div className="overflow-hidden rounded-lg border">
                  <div className="min-w-0">
                    <Editor
                      key={toolType}
                      onMount={(editor) => {
                        editorRef.current = editor;
                        editor.onDidDispose(() => {
                          if (editorRef.current === editor) editorRef.current = null;
                        });
                      }}
                      height="250px"
                      defaultLanguage={commandMode ? "json" : sqlMode ? "sql" : "plaintext"}
                      theme={dark ? EDITOR_THEME.dark : EDITOR_THEME.light}
                      value={editorValue}
                      onChange={(v) =>
                        commandMode
                          ? setOptions((prev) => ({ ...prev, commands: v ?? "" }))
                          : setStatement(v ?? "")
                      }
                      options={{
                        minimap: { enabled: false },
                        fontSize: 13,
                        lineHeight: 22,
                        lineNumbersMinChars: 3,
                        folding: false,
                        wordBasedSuggestions: "currentDocument",
                        wrappingIndent: "indent",
                        lineNumbers: "on",
                        scrollBeyondLastLine: false,
                        automaticLayout: true,
                      }}
                    />
                  </div>
                </div>

                {commandMode && (
                  <p className="text-xs text-muted-foreground">
                    {msg("例：")}
                    <code>{'[["GET", "$key"]]'}</code>
                    {msg("，在输入参数中定义")} <code>key</code>
                    {msg("。")}
                  </p>
                )}

                {sqlMode &&
                  linkable &&
                  (!!parsed.warning ||
                    params.length > parsed.items.length ||
                    needsConversion ||
                    missing.length > 0) && (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs">
                      <span role="status" className="text-amber-700 dark:text-amber-300">
                        {parsed.warning
                          ? parsed.warning
                          : params.length > parsed.items.length
                            ? msg("参数多于占位符，请核对")
                            : needsConversion
                              ? msg("检测到占位符语法与当前数据源驱动不一致，建议一键转换")
                              : msg("SQL 中有 {0} 个占位符尚未绑定参数", missing.length)}
                      </span>
                      {!parsed.warning && (needsConversion || missing.length > 0) && (
                        <Button size="xs" variant="secondary" onClick={syncParams}>
                          {needsConversion
                            ? msg("转换并同步")
                            : msg("补齐 {0} 个参数", missing.length)}
                        </Button>
                      )}
                    </div>
                  )}
              </div>
            ) : (
              <div className="rounded-lg border p-4">
                {activeMode ? (
                  <DynamicForm
                    key={toolType}
                    fields={extraFields}
                    value={options}
                    onChange={setOptions}
                    flattenOptional
                  />
                ) : (
                  <p className="text-center text-xs text-muted-foreground">
                    {msg("请先选择数据源和工具类型")}
                  </p>
                )}
              </div>
            )}

            {/* Parsed Parameters & Template Parameters Table (Editable via Row Modal, No Manual Add) */}
            {(acceptsParams || (acceptsTemplates && templates.length > 0)) && (
              <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Label className="text-xs">
                      {msg("入参定义与参数绑定")} ({params.length + templates.length})
                    </Label>
                    <span className="text-2xs text-muted-foreground">
                      {msg("随 SQL 自动解析，点击右侧可编辑语义与默认值")}
                    </span>
                  </div>
                  <a href="#yaml" className="text-2xs text-primary hover:underline">
                    {msg("在 YAML 配置中编辑 →")}
                  </a>
                </div>
                {(sqlHint && params.length > 0) || (acceptsTemplates && sqlTemplateNames.size > 0) ? (
                  <div className="flex flex-wrap items-center justify-between gap-2 text-2xs text-muted-foreground">
                    <span>{sqlHint && params.length > 0 ? sqlHint : ""}</span>
                    {acceptsTemplates && sqlTemplateNames.size > 0 && (
                      <span>{msg("含 {0} 个由 SQL {{ .变量 }} 自动识别的模板参数", sqlTemplateNames.size)}</span>
                    )}
                  </div>
                ) : null}
                <div className="overflow-hidden rounded-lg border">
                  <Table className="w-full">
                    <TableHeader>
                      <TableRow className="bg-muted/40">
                        <TableHead className="w-[155px] px-2.5 text-2xs">{msg("参数名")}</TableHead>
                        <TableHead className="w-[78px] px-2 text-2xs">{msg("类型")}</TableHead>
                        <TableHead className="px-2.5 text-2xs">{msg("语义说明 (给 LLM 看)")}</TableHead>
                        <TableHead className="w-[144px] px-2 text-2xs">{msg("默认值")}</TableHead>
                        <TableHead className="w-[68px] px-1.5 text-right">{msg("操作")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {params.length === 0 && templates.length === 0 && (!sqlMode || !linkable || parsed.items.length === 0) ? (
                        <TableRow>
                          <TableCell
                            colSpan={5}
                            className="py-4 text-center text-xs text-muted-foreground"
                          >
                            {msg("无入参（直接执行预定义查询）")}
                          </TableCell>
                        </TableRow>
                      ) : (
                        <>
                          {params.map((p, idx) => {
                            const matchedSlot = sqlMode
                              ? parsed.items.find((s) =>
                                  s.named ? s.name === p.name : s.index - 1 === idx,
                                )
                              : undefined;
                            const unreferenced = sqlMode && linkable && !parsed.warning && !matchedSlot;
                            return (
                              <TableRow key={"p-" + idx} id={"param-row-" + idx}>
                                <TableCell className="px-2.5 py-2 align-top whitespace-normal">
                                  <div className="flex flex-wrap items-center gap-1.5">
                                    <code className="break-all font-mono text-xs font-medium text-foreground">
                                      {p.name || `param${idx + 1}`}
                                    </code>
                                    {unreferenced && (
                                      <Badge variant="outline" className="px-1 py-0 text-3xs font-normal text-amber-600 dark:text-amber-400">
                                        {msg("SQL 未引用")}
                                      </Badge>
                                    )}
                                  </div>
                                </TableCell>
                                <TableCell className="px-2 py-2 align-top">
                                  <Badge variant="secondary" className="font-mono text-2xs font-normal">
                                    {p.type || "string"}
                                  </Badge>
                                </TableCell>
                                <TableCell className="px-2.5 py-2 align-top whitespace-normal">
                                  <p className="text-xs leading-relaxed text-muted-foreground">
                                    {p.description || "—"}
                                  </p>
                                </TableCell>
                                <TableCell className="px-2 py-2 align-top whitespace-normal">
                                  {p.default != null && p.default !== "" ? (
                                    <code className="inline-block rounded bg-muted/60 px-1.5 py-0.5 font-mono text-2xs">
                                      {String(p.default)}
                                    </code>
                                  ) : (
                                    <span className="text-xs text-muted-foreground">—</span>
                                  )}
                                </TableCell>
                                <TableCell className="px-1.5 py-1.5 text-right align-top">
                                  <div className="flex items-center justify-end gap-0.5">
                                    {sqlMode && (
                                      <Button
                                        size="icon-xs"
                                        variant="ghost"
                                        disabled={!matchedSlot}
                                        aria-label={msg("在 SQL 中定位 ") + (p.name || idx + 1)}
                                        title={
                                          matchedSlot
                                            ? msg("在 SQL 中定位")
                                            : msg("SQL 中尚未找到对应占位符")
                                        }
                                        onClick={() => matchedSlot && selectSlot(matchedSlot)}
                                      >
                                        <Crosshair className="size-3.5 text-muted-foreground hover:text-primary" />
                                      </Button>
                                    )}
                                    <Button
                                      size="icon-xs"
                                      variant="ghost"
                                      aria-label={msg("编辑参数 ") + (p.name || idx + 1)}
                                      title={msg("编辑参数")}
                                      onClick={() => openParamEdit("param", idx, p, unreferenced)}
                                    >
                                      <Pencil className="size-3.5 text-muted-foreground hover:text-primary" />
                                    </Button>
                                  </div>
                                </TableCell>
                              </TableRow>
                            );
                          })}
                          {sqlMode &&
                            linkable &&
                            !parsed.warning &&
                            missing.map((slot) => (
                              <TableRow key={"missing-" + slot.index} className="bg-amber-500/5">
                                <TableCell className="px-2.5 py-2 align-top whitespace-normal">
                                  <div className="flex flex-wrap items-center gap-1.5">
                                    <code className="font-mono text-xs font-medium text-amber-700 dark:text-amber-300">
                                      {slot.name}
                                    </code>
                                    <Badge variant="outline" className="px-1 py-0 text-3xs font-normal text-amber-600 dark:text-amber-400">
                                      {msg("待绑定")}
                                    </Badge>
                                  </div>
                                </TableCell>
                                <TableCell className="px-2 py-2 align-top">
                                  <Badge variant="secondary" className="font-mono text-2xs font-normal">
                                    string
                                  </Badge>
                                </TableCell>
                                <TableCell className="px-2.5 py-2 align-top whitespace-normal">
                                  <span className="text-xs text-amber-700 dark:text-amber-300">
                                    {msg("由 SQL 占位符 {0} 解析，点击上方补齐参数或在 YAML 中配置名称与说明。", slot.marker)}
                                  </span>
                                </TableCell>
                                <TableCell className="px-2 py-2 align-top">
                                  <span className="text-xs text-muted-foreground">—</span>
                                </TableCell>
                                <TableCell className="px-1.5 py-1.5 text-right align-top">
                                  <Button
                                    size="icon-xs"
                                    variant="ghost"
                                    aria-label={msg("在 SQL 中定位 ") + slot.name}
                                    title={msg("在 SQL 中定位")}
                                    onClick={() => selectSlot(slot)}
                                  >
                                    <Crosshair className="size-3.5 text-amber-600 dark:text-amber-400" />
                                  </Button>
                                </TableCell>
                              </TableRow>
                            ))}
                          {acceptsTemplates &&
                            templates.map((tp, tIdx) => {
                              const allowed = tp.allowedValues ?? [];
                              const inSql = sqlTemplateNames.has(tp.name);
                              return (
                                <TableRow
                                  key={"tp-" + tp.name}
                                  id={"template-row-" + tp.name}
                                  className="bg-muted/15"
                                >
                                  <TableCell className="px-2.5 py-2 align-top whitespace-normal">
                                    <div className="flex flex-wrap items-center gap-1.5">
                                      <code
                                        className="break-all font-mono text-xs font-medium text-primary"
                                        title={inSql ? msg("由 SQL 模板中的 .{0} 自动识别", tp.name) : msg("配置中声明的附加模板参数")}
                                      >
                                        {tp.name}
                                      </code>
                                      <Badge
                                        variant="secondary"
                                        title={
                                          inSql
                                            ? msg("由 SQL 中的 {{ .变量 }} 表达式自动识别，修改 SQL 会自动同步")
                                            : msg("配置中声明的附加模板参数（未在 SQL 中插值，透传给工具/前端使用）")
                                        }
                                        className="shrink-0 cursor-help px-1 py-0 text-3xs font-normal"
                                      >
                                        {inSql ? msg("模板") : msg("扩展模板")}
                                      </Badge>
                                    </div>
                                  </TableCell>
                                  <TableCell className="px-2 py-2 align-top">
                                    <Badge variant="secondary" className="font-mono text-2xs font-normal">
                                      {tp.type || "string"}
                                    </Badge>
                                  </TableCell>
                                  <TableCell className="space-y-1.5 px-2.5 py-2 align-top whitespace-normal">
                                    <p className="text-xs leading-relaxed text-muted-foreground">
                                      {tp.description || "—"}
                                    </p>
                                    {allowed.length > 0 && (
                                      <div className="flex flex-wrap items-center gap-1">
                                        <span className="text-2xs text-muted-foreground">
                                          {msg("允许值")}：
                                        </span>
                                        {allowed.map((val, i) => (
                                          <Badge
                                            key={i}
                                            variant="outline"
                                            className="px-1.5 py-0 font-mono text-3xs font-normal"
                                          >
                                            {String(val)}
                                          </Badge>
                                        ))}
                                      </div>
                                    )}
                                  </TableCell>
                                  <TableCell className="px-2 py-2 align-top whitespace-normal">
                                    {tp.default != null && tp.default !== "" ? (
                                      <code className="inline-block rounded bg-muted/60 px-1.5 py-0.5 font-mono text-2xs">
                                        {String(tp.default)}
                                      </code>
                                    ) : (
                                      <span className="text-xs text-muted-foreground">—</span>
                                    )}
                                  </TableCell>
                                  <TableCell className="px-1.5 py-1.5 text-right align-top">
                                    <div className="flex items-center justify-end gap-0.5">
                                      {sqlMode && (
                                        <Button
                                          size="icon-xs"
                                          variant="ghost"
                                          disabled={!inSql}
                                          aria-label={msg("在 SQL 中定位 ") + tp.name}
                                          title={inSql ? msg("在 SQL 中定位") : msg("未在 SQL 中引用")}
                                          onClick={() => inSql && locateTemplateInSql(tp.name)}
                                        >
                                          <Crosshair className="size-3.5 text-muted-foreground hover:text-primary" />
                                        </Button>
                                      )}
                                      <Button
                                        size="icon-xs"
                                        variant="ghost"
                                        aria-label={msg("编辑参数 ") + tp.name}
                                        title={msg("编辑参数")}
                                        onClick={() => openParamEdit("template", tIdx, tp)}
                                      >
                                        <Pencil className="size-3.5 text-muted-foreground hover:text-primary" />
                                      </Button>
                                    </div>
                                  </TableCell>
                                </TableRow>
                              );
                            })}
                        </>
                      )}
                    </TableBody>
                  </Table>
                </div>
              </div>
            )}

            {/* Advanced Options, Mode Switcher & AuthRequired */}
            {((code && extraFields.length > 0) || authRequiredList.length > 0 || matchingModes.length > 1 || !!activeMode) && (
              <Disclosure
                title={msg("高级配置与鉴权要求")}
                defaultOpen={authRequiredList.length > 0}
                className="rounded-lg border px-3 py-2"
              >
                <div className="space-y-3 pt-2">
                  {matchingModes.length > 1 && (
                    <div className="space-y-1.5">
                      <Label className="text-xs">{msg("工具类型 (type)")}</Label>
                      <Select
                        value={toolType}
                        disabled={saveMut.isPending || debugMut.isPending}
                        onValueChange={(value) => {
                          const mode = matchingModes.find((m) => m.type === value);
                          if (mode && value !== toolType) switchMode(mode);
                        }}
                      >
                        <SelectTrigger aria-label={msg("工具类型")} className="h-8 w-full text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {matchingModes.map((m) => (
                            <SelectItem key={m.type} value={m.type}>
                              {m.label} · {m.type}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  )}
                  <div className="space-y-1.5">
                    <Label htmlFor="tool-auth-req" className="text-xs">
                      {msg("调用鉴权要求 (authRequired，逗号分隔)")}
                    </Label>
                    <Input
                      id="tool-auth-req"
                      value={authRequiredText}
                      onChange={(e) => setAuthRequiredText(e.target.value)}
                      placeholder={msg("留空表示跟随端点访问控制")}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                  {code && extraFields.length > 0 && (
                    <DynamicForm
                      key={toolType}
                      fields={extraFields}
                      value={options}
                      onChange={setOptions}
                      flattenOptional
                    />
                  )}
                </div>
              </Disclosure>
            )}
          </div>
        </ScrollArea>
      </Card>

      {/* Right Drawer: Live Playground & YAML Preview */}
      <Sheet open={playgroundOpen} onOpenChange={setPlaygroundOpen}>
        <SheetContent
          side="right"
          showCloseButton={false}
          className="w-full gap-0 p-0"
          style={{ width: "min(440px, 100vw)", maxWidth: "min(440px, 100vw)" }}
        >
          <SheetHeader className="flex-row items-center justify-between gap-2 space-y-0 border-b bg-muted/30 px-4 py-2.5">
            <div className="flex min-w-0 items-center gap-1.5 text-xs font-semibold">
              <PlayCircle className="size-4 shrink-0 text-primary" />
              <SheetTitle className="truncate text-xs font-semibold">
                {msg("实时调试台 (Playground)")}
              </SheetTitle>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <span className="text-3xs text-muted-foreground">JSON-RPC tools/call</span>
              <SheetClose asChild>
                <Button variant="ghost" size="icon-sm" className="size-7" aria-label={msg("关闭")}>
                  <X className="size-4" />
                </Button>
              </SheetClose>
            </div>
            <SheetDescription className="sr-only">
              {msg("实时调试台 (Playground)")}
            </SheetDescription>
          </SheetHeader>

          <ScrollArea className="min-h-0 flex-1">
          <div className="min-w-0 space-y-4 p-4 text-xs">
            {/* Parameter Form */}
            <div className="min-w-0 space-y-3">
              {inputs.length > 0 ? (
                <Arguments fields={inputs} raw={debugArgs} setRaw={setDebugArgs} />
              ) : (
                <div className="rounded-lg bg-muted/50 p-3 text-xs text-muted-foreground">
                  {msg("该工具无需入参，点击下方按钮直接执行测试。")}
                </div>
              )}

              <Button
                className="w-full"
                size="sm"
                onClick={runTool}
                disabled={debugMut.isPending || !activeMode || !sourceName}
                title="Ctrl / ⌘ + Enter"
              >
                <Play className="size-3.5" />
                {debugMut.isPending ? msg("执行中…") : msg("运行 Tool 测试")}
              </Button>
            </div>

            {/* Execution Result */}
            {!debugOutput ? (
              <div className="rounded-lg border border-dashed p-4 text-center text-2xs leading-relaxed text-muted-foreground">
                {debugMut.isPending
                  ? msg("正在执行…")
                  : msg("点击上方「运行 Tool 测试」执行实时调试并查看返回结果")}
              </div>
            ) : !debugOutput.ok ? (
              <Alert variant="destructive">
                <AlertDescription className="font-mono text-xs break-all">
                  {debugOutput.error}
                </AlertDescription>
              </Alert>
            ) : (
              <div className="min-w-0 space-y-2 rounded-lg border bg-emerald-500/5 p-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5">
                    <Badge variant="secondary" className="bg-emerald-500/10 text-2xs text-emerald-700 dark:text-emerald-300">
                      200 OK · {debugOutput.durationMs ?? 0} ms
                    </Badge>
                    {requestKey !== lastRequest.current && (
                      <span className="text-3xs text-muted-foreground">{msg("上次结果")}</span>
                    )}
                  </div>
                  <Tabs
                    value={debugTab}
                    onValueChange={(v) => setDebugTab(v as "table" | "json" | "sql")}
                  >
                    <TabsList className="h-7">
                      <TabsTrigger value="table" className="px-2 text-2xs">
                        {msg("表格")}
                      </TabsTrigger>
                      <TabsTrigger value="json" className="px-2 text-2xs">
                        JSON
                      </TabsTrigger>
                      {renderedSQL && (
                        <TabsTrigger value="sql" className="px-2 text-2xs">
                          SQL
                        </TabsTrigger>
                      )}
                    </TabsList>
                  </Tabs>
                </div>

                {debugTab === "table" && (
                  <div className="max-h-64 overflow-auto rounded border bg-card p-2">
                    <ToolResult result={debugOutput.result} />
                  </div>
                )}
                {debugTab === "json" && (
                  <pre className="max-h-64 overflow-auto rounded border bg-muted/60 p-2 font-mono text-2xs">
                    {JSON.stringify(debugOutput.result, null, 2)}
                  </pre>
                )}
                {debugTab === "sql" && renderedSQL && (
                  <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded border bg-muted/60 p-2 font-mono text-2xs">
                    {renderedSQL}
                  </pre>
                )}
              </div>
            )}

            {/* Output Fields Summary */}
            {!!output?.fields.length && (
              <Disclosure
                title={`${msg("输出字段")} (${output.fields.length})`}
                className="rounded-lg border px-3 py-2"
              >
                <dl className="divide-y pt-1 text-2xs">
                  {output.fields.map((f) => (
                    <div key={f.name} className="flex justify-between gap-2 py-1 font-mono">
                      <dt className="truncate">{f.name || msg("（空字段名）")}</dt>
                      <dd className="shrink-0 text-muted-foreground">{f.type}</dd>
                    </div>
                  ))}
                </dl>
              </Disclosure>
            )}

            {/* Mini YAML Preview */}
            <div className="space-y-1.5 border-t pt-3">
              <div className="flex items-center justify-between text-2xs font-medium text-muted-foreground">
                <span className="flex items-center gap-1">
                  <Wrench className="size-3" />
                  {msg("YAML 片段预览")}
                </span>
                <Button
                  variant="link"
                  size="fit"
                  className="h-auto p-0 text-2xs"
                  onClick={() => copyText(yamlPreview)}
                >
                  <Copy className="size-3" />
                  {msg("复制")}
                </Button>
              </div>
              <pre className="max-h-48 overflow-auto rounded-lg border bg-muted/50 p-2.5 font-mono text-2xs leading-relaxed">
                {yamlPreview}
              </pre>
            </div>
          </div>
          </ScrollArea>
        </SheetContent>
      </Sheet>

      <Dialog open={!!editingParam} onOpenChange={(open) => !open && setEditingParam(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="font-mono text-sm">
              {msg("编辑参数")} · {editingParam?.draft.name || "param"}
            </DialogTitle>
            <DialogDescription className="text-xs">
              {editingParam?.kind === "template"
                ? msg("可修改模板参数的类型、LLM 说明、默认值与允许值（变量名与 SQL 模板绑定）。")
                : msg("可修改该占位符对应的参数名、类型、LLM 说明与默认值（参数个数随 SQL 占位符自动同步）。")}
            </DialogDescription>
          </DialogHeader>
          {editingParam && (
            <div className="space-y-3.5 text-xs">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="edit-param-name" className="text-xs">
                    {msg("参数名")}
                  </Label>
                  <Input
                    id="edit-param-name"
                    disabled={editingParam.kind === "template"}
                    value={editingParam.draft.name}
                    onChange={(e) =>
                      setEditingParam({
                        ...editingParam,
                        draft: { ...editingParam.draft, name: e.target.value },
                      })
                    }
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="edit-param-type" className="text-xs">
                    {msg("类型")}
                  </Label>
                  <Select
                    value={editingParam.draft.type || "string"}
                    onValueChange={(val) =>
                      setEditingParam({
                        ...editingParam,
                        draft: { ...editingParam.draft, type: val },
                      })
                    }
                  >
                    <SelectTrigger id="edit-param-type" className="h-8 w-full text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {(editingParam.kind === "template"
                        ? ["string", "integer", "float", "boolean"]
                        : ["string", "integer", "float", "boolean", "array"]
                      ).map((type) => (
                        <SelectItem key={type} value={type}>
                          {type}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="edit-param-desc" className="text-xs">
                  {msg("语义说明 (给 LLM 看)")}
                </Label>
                <Textarea
                  id="edit-param-desc"
                  rows={3}
                  value={editingParam.draft.description ?? ""}
                  placeholder={msg("说明参数含义与格式")}
                  onChange={(e) =>
                    setEditingParam({
                      ...editingParam,
                      draft: { ...editingParam.draft, description: e.target.value },
                    })
                  }
                  className="text-xs leading-relaxed"
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="edit-param-default" className="text-xs">
                  {msg("默认值")}
                </Label>
                <Input
                  id="edit-param-default"
                  value={editingParam.defaultText}
                  placeholder={msg("留空表示无默认值")}
                  onChange={(e) =>
                    setEditingParam({
                      ...editingParam,
                      defaultText: e.target.value,
                    })
                  }
                  className="h-8 font-mono text-xs"
                />
              </div>

              {editingParam.kind === "template" && (
                <div className="space-y-2">
                  <Label className="text-xs">{msg("允许值")}</Label>
                  <div className="flex flex-wrap gap-1.5">
                    {(editingParam.draft.allowedValues ?? []).map((val, i) => (
                      <Badge key={i} variant="secondary" className="gap-1 font-mono text-2xs font-normal">
                        <span>{String(val)}</span>
                        <button
                          type="button"
                          aria-label={msg("移除") + " " + String(val)}
                          onClick={() =>
                            setEditingParam({
                              ...editingParam,
                              draft: {
                                ...editingParam.draft,
                                allowedValues: (editingParam.draft.allowedValues ?? []).filter(
                                  (_, j) => j !== i,
                                ),
                              },
                            })
                          }
                          className="rounded-full hover:text-destructive"
                        >
                          <X className="size-3" />
                        </button>
                      </Badge>
                    ))}
                  </div>
                  <div className="flex gap-2">
                    <Input
                      value={editingParam.newAllowed}
                      placeholder={msg("输入允许值后回车或点击添加")}
                      className="h-8 font-mono text-xs"
                      onChange={(e) =>
                        setEditingParam({ ...editingParam, newAllowed: e.target.value })
                      }
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          const val = editingParam.newAllowed.trim();
                          if (!val) return;
                          const prev = editingParam.draft.allowedValues ?? [];
                          if (!prev.some((x) => String(x) === val)) {
                            setEditingParam({
                              ...editingParam,
                              newAllowed: "",
                              draft: { ...editingParam.draft, allowedValues: [...prev, val] },
                            });
                          } else {
                            setEditingParam({ ...editingParam, newAllowed: "" });
                          }
                        }
                      }}
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        const val = editingParam.newAllowed.trim();
                        if (!val) return;
                        const prev = editingParam.draft.allowedValues ?? [];
                        setEditingParam({
                          ...editingParam,
                          newAllowed: "",
                          draft: {
                            ...editingParam.draft,
                            allowedValues: prev.some((x) => String(x) === val)
                              ? prev
                              : [...prev, val],
                          },
                        });
                      }}
                    >
                      {msg("添加")}
                    </Button>
                  </div>
                </div>
              )}
            </div>
          )}
          <DialogFooter className="flex-wrap justify-between gap-2 sm:justify-between">
            <div>
              {editingParam?.kind === "param" && editingParam.unreferenced && (
                <Button
                  type="button"
                  variant="ghost"
                  className="text-destructive hover:text-destructive"
                  onClick={() => {
                    setParams(params.filter((_, i) => i !== editingParam.index));
                    setEditingParam(null);
                  }}
                >
                  <Trash2 className="size-3.5" />
                  {msg("移除未引用参数")}
                </Button>
              )}
            </div>
            <div className="flex gap-2">
              <Button type="button" variant="outline" onClick={() => setEditingParam(null)}>
                {msg("取消")}
              </Button>
              <Button type="button" onClick={applyParamEdit}>
                {msg("应用修改")}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
