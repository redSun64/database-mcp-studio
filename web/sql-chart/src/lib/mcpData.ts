export type RowRecord = Record<string, unknown>;

export type WidgetType = "metric" | "bar" | "line" | "pie" | "table";

export interface ColumnMeta {
  name: string;
  type: "string" | "number" | "boolean" | "date";
}

export interface QueryMeta {
  dialect: string;
  sql: string;
  params?: unknown[];
}

export interface WidgetHint {
  type: WidgetType;
  xField?: string;
  yFields: string[];
  title?: string;
  unit?: string;
}

export interface ParsedWidgetPayload {
  rows: RowRecord[];
  columns: ColumnMeta[];
  query: QueryMeta | null;
  widget: WidgetHint;
}

export interface ToolResultLike {
  isError?: boolean;
  content?: Array<{ type?: string; text?: string }>;
  structuredContent?: unknown;
}

const WIDGET_TYPES = new Set<WidgetType>(["metric", "bar", "line", "pie", "table"]);

export function toNumber(val: unknown): number | null {
  if (typeof val === "number" && Number.isFinite(val)) return val;
  if (typeof val === "string" && val.trim() !== "") {
    const n = Number(val);
    if (Number.isFinite(n)) return n;
  }
  return null;
}

export function formatCellValue(val: unknown, unit?: string): string {
  if (val === null || val === undefined || val === "") return "—";
  const n = toNumber(val);
  if (n !== null && typeof val !== "boolean") {
    const formatted = Number.isInteger(n) ? n.toLocaleString("zh-CN") : n.toFixed(2).replace(/\.?0+$/, "");
    if (unit === "%") return `${formatted}%`;
    if (unit) return `${formatted} ${unit}`;
    return formatted;
  }
  return String(val);
}

function inferColumnsFromRows(rows: RowRecord[]): ColumnMeta[] {
  if (rows.length === 0) return [];
  const names: string[] = [];
  const seen = new Set<string>();
  for (const row of rows) {
    for (const key of Object.keys(row)) {
      if (!seen.has(key)) {
        seen.add(key);
        names.push(key);
      }
    }
  }
  return names.map((name) => {
    const sample = rows.find((r) => r[name] !== null && r[name] !== undefined)?.[name];
    const isDate =
      typeof sample === "string" &&
      (name.toLowerCase().includes("date") || name.toLowerCase().includes("time")) &&
      /^\d{4}-\d{2}/.test(sample);
    const isNumber =
      (typeof sample === "number" && Number.isFinite(sample)) ||
      (typeof sample === "string" && !isDate && !/^0\d/.test(sample.trim()) && toNumber(sample) !== null);
    return {
      name,
      type: isNumber ? "number" : isDate ? "date" : typeof sample === "boolean" ? "boolean" : "string",
    };
  });
}

function normalizeColumns(raw: unknown, rows: RowRecord[]): ColumnMeta[] {
  if (!Array.isArray(raw)) return inferColumnsFromRows(rows);
  const cols: ColumnMeta[] = [];
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue;
    const obj = item as Record<string, unknown>;
    if (typeof obj.name !== "string" || !obj.name) continue;
    const rawType = String(obj.type ?? "string").toLowerCase();
    const type: ColumnMeta["type"] =
      rawType === "number" || rawType === "boolean" || rawType === "date" ? rawType : "string";
    cols.push({ name: obj.name, type });
  }
  return cols.length > 0 ? cols : inferColumnsFromRows(rows);
}

function normalizeQuery(raw: Record<string, unknown> | null | undefined, fallbackSQL?: string): QueryMeta | null {
  if (!raw && !fallbackSQL) return null;
  const dialect = String(raw?.dialect ?? "");
  let sql = "";
  if (typeof raw?.sql === "string" && raw.sql) {
    sql = raw.sql;
  } else if (typeof raw?.statement === "string" && raw.statement) {
    // Legacy content[] fallback: inline positional params when possible.
    const params = Array.isArray(raw.params) ? raw.params : [];
    sql = formatLegacySQL(raw.statement, params);
  } else if (fallbackSQL) {
    sql = fallbackSQL;
  }
  const query: QueryMeta = { dialect, sql };
  if (Array.isArray(raw?.params)) query.params = raw.params;
  return query;
}

function formatLegacySQL(statement: string, params: unknown[]): string {
  if (params.length === 0) return statement;
  let idx = 0;
  return statement.replace(/\?/g, () => {
    if (idx >= params.length) return "?";
    const v = params[idx++];
    if (v === null || v === undefined) return "NULL";
    if (typeof v === "number" || typeof v === "boolean") return String(v);
    return `'${String(v).replace(/'/g, "''")}'`;
  });
}

function normalizeYFields(rawWidget?: Record<string, unknown>, args?: Record<string, unknown>): string[] {
  const source = rawWidget?.yFields ?? args?.y_fields;
  if (Array.isArray(source)) {
    return source.map((item) => String(item).trim()).filter(Boolean);
  }
  if (typeof source === "string") {
    return source
      .split(",")
      .map((item) => item.trim())
      .filter(Boolean);
  }
  return [];
}

function inferWidgetHint(
  rows: RowRecord[],
  columns: ColumnMeta[],
  rawWidget?: Record<string, unknown>,
  args?: Record<string, unknown>,
): WidgetHint {
  const rawType = String(rawWidget?.type ?? args?.chart_type ?? "").toLowerCase() as WidgetType;
  const type: WidgetType = WIDGET_TYPES.has(rawType)
    ? rawType
    : rows.length === 0
      ? "table"
      : "table";
  const xField =
    typeof rawWidget?.xField === "string" && rawWidget.xField
      ? rawWidget.xField
      : typeof args?.x_field === "string" && args.x_field
        ? args.x_field
        : undefined;
  const yFields = normalizeYFields(rawWidget, args);
  const title =
    (typeof rawWidget?.title === "string" && rawWidget.title.trim()) ||
    (typeof args?.title === "string" && args.title.trim()) ||
    undefined;
  const unit =
    (typeof rawWidget?.unit === "string" && rawWidget.unit.trim()) ||
    (typeof args?.unit === "string" && args.unit.trim()) ||
    undefined;
  return { type, xField, yFields, title, unit };
}

export function deriveTitle(widget: WidgetHint, columns: ColumnMeta[]): string {
  if (widget.title) return widget.title;
  if (widget.xField && widget.yFields.length > 0) {
    return `${widget.xField} · ${widget.yFields.join(" / ")}`;
  }
  if (widget.yFields.length > 0) return widget.yFields.join(" / ");
  if (columns.length > 0) return columns.map((c) => c.name).join(" / ");
  return "查询结果";
}

export function parseToolResult(
  result: ToolResultLike | null | undefined,
  fallbackArgs?: Record<string, unknown>,
): ParsedWidgetPayload {
  const empty: ParsedWidgetPayload = {
    rows: [],
    columns: [],
    query: null,
    widget: { type: "table", yFields: [] },
  };
  if (!result || result.isError) return empty;

  const sc = result.structuredContent;
  if (sc && typeof sc === "object" && !Array.isArray(sc)) {
    const obj = sc as Record<string, unknown>;
    if (Array.isArray(obj.rows) || obj.query) {
      const rows = Array.isArray(obj.rows)
        ? obj.rows.filter((r): r is RowRecord => Boolean(r) && typeof r === "object" && !Array.isArray(r))
        : [];
      const columns = normalizeColumns(obj.columns, rows);
      const query = normalizeQuery(
        obj.query && typeof obj.query === "object" ? (obj.query as Record<string, unknown>) : null,
      );
      const widget = inferWidgetHint(
        rows,
        columns,
        obj.widget && typeof obj.widget === "object" ? (obj.widget as Record<string, unknown>) : undefined,
        fallbackArgs,
      );
      return { rows, columns, query, widget };
    }
  }

  // Fallback for legacy tools returning rows and query metadata in content[].
  const rows: RowRecord[] = [];
  let fallbackQuery: QueryMeta | null = null;
  for (const part of result.content ?? []) {
    if (part?.type !== "text" || typeof part.text !== "string") continue;
    const raw = part.text.trim();
    if (!raw.startsWith("{") && !raw.startsWith("[")) continue;
    try {
      const parsed: unknown = JSON.parse(raw);
      if (Array.isArray(parsed)) {
        for (const item of parsed) {
          if (item && typeof item === "object" && !Array.isArray(item)) rows.push(item as RowRecord);
        }
      } else if (parsed && typeof parsed === "object") {
        const obj = parsed as Record<string, unknown>;
        if (obj.__queryMeta__ && typeof obj.__queryMeta__ === "object") {
          fallbackQuery = normalizeQuery(obj.__queryMeta__ as Record<string, unknown>);
        } else if (
          typeof obj.sql === "string" &&
          Object.keys(obj).every((key) => key === "sql" || key === "rowCount")
        ) {
          fallbackQuery = normalizeQuery({ sql: obj.sql }, String(obj.sql));
        } else {
          rows.push(obj as RowRecord);
        }
      }
    } catch {
      // ignore non-json text
    }
  }
  const columns = inferColumnsFromRows(rows);
  return {
    rows,
    columns,
    query: fallbackQuery,
    widget: inferWidgetHint(rows, columns, undefined, fallbackArgs),
  };
}

export function exportRowsToCsv(rows: RowRecord[], columnNames: string[], filename = "query-result.csv"): void {
  if (rows.length === 0) return;
  const cols = columnNames.length > 0 ? columnNames : Object.keys(rows[0]);
  const esc = (v: unknown) => {
    const s = v === null || v === undefined ? "" : String(v);
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  const header = cols.map((c) => esc(c)).join(",");
  const body = rows.map((r) => cols.map((c) => esc(r[c])).join(",")).join("\n");
  const blob = new Blob(["\uFEFF" + header + "\n" + body], { type: "text/csv;charset=utf-8;" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
