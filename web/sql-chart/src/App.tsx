import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useApp } from "@modelcontextprotocol/ext-apps/react";
import {
  AlertTriangle,
  ArrowUpDown,
  BarChart3,
  Check,
  Code2,
  Copy,
  Download,
  Hash,
  LineChart as LineChartIcon,
  Maximize2,
  Minimize2,
  PieChart as PieChartIcon,
  Table2,
} from "lucide-react";
import { EChartPanel } from "./components/EChartPanel";
import {
  deriveTitle,
  exportRowsToCsv,
  formatCellValue,
  parseToolResult,
  toNumber,
  type ParsedWidgetPayload,
  type ToolResultLike,
  type WidgetHint,
  type WidgetType,
} from "./lib/mcpData";

const STANDALONE_SAMPLES: Record<string, ToolResultLike> = {
  metric: {
    structuredContent: {
      rows: [{ order_count: 12 }],
      columns: [{ name: "order_count", type: "number" }],
      query: { dialect: "mysql", sql: "SELECT COUNT(*) AS order_count FROM orders" },
      widget: { type: "metric", title: "订单总数", yFields: ["order_count"], unit: "单" },
    },
  },
  bar: {
    structuredContent: {
      rows: [
        { category: "华东", amount: 42 },
        { category: "华北", amount: 31 },
        { category: "华南", amount: 27 },
      ],
      columns: [
        { name: "category", type: "string" },
        { name: "amount", type: "number" },
      ],
      query: {
        dialect: "mysql",
        sql: "SELECT category, SUM(amount) AS amount FROM orders GROUP BY category",
      },
      widget: { type: "bar", title: "区域金额对比", xField: "category", yFields: ["amount"], unit: "元" },
    },
  },
  line: {
    structuredContent: {
      rows: [
        { stat_date: "2026-12-01", order_count: 12 },
        { stat_date: "2026-12-02", order_count: 18 },
        { stat_date: "2026-12-03", order_count: 15 },
        { stat_date: "2026-12-04", order_count: 22 },
      ],
      columns: [
        { name: "stat_date", type: "date" },
        { name: "order_count", type: "number" },
      ],
      query: {
        dialect: "postgres",
        sql: "SELECT stat_date, order_count FROM daily_stats ORDER BY stat_date",
      },
      widget: { type: "line", title: "近 30 天趋势", xField: "stat_date", yFields: ["order_count"], unit: "单" },
    },
  },
  pie: {
    structuredContent: {
      rows: [
        { status: "active", status_count: 9 },
        { status: "pending", status_count: 5 },
        { status: "closed", status_count: 26 },
      ],
      columns: [
        { name: "status", type: "string" },
        { name: "status_count", type: "number" },
      ],
      query: {
        dialect: "sqlite",
        sql: "SELECT status, COUNT(*) AS status_count FROM tasks GROUP BY status",
      },
      widget: { type: "pie", title: "任务状态分布", xField: "status", yFields: ["status_count"], unit: "条" },
    },
  },
  table: {
    structuredContent: {
      rows: [
        { id: 1, tenant_tag: "ACME", total: 100 },
        { id: 2, tenant_tag: "ACME", total: 250 },
      ],
      columns: [
        { name: "id", type: "number" },
        { name: "tenant_tag", type: "string" },
        { name: "total", type: "number" },
      ],
      query: { dialect: "mssql", sql: "SELECT id, tenant_tag, total FROM orders ORDER BY id" },
      widget: { type: "table", title: "订单明细", yFields: [] },
    },
  },
};

function materializeWidget(widget: WidgetHint, mode: WidgetType, title: string) {
  const out: Record<string, unknown> = { type: mode, title };
  if (widget.xField) out.xField = widget.xField;
  out.yFields = widget.yFields;
  if (widget.unit) out.unit = widget.unit;
  return out;
}

export function App() {
  const [payload, setPayload] = useState<ParsedWidgetPayload>({
    rows: [],
    columns: [],
    query: null,
    widget: { type: "table", yFields: [] },
  });
  const fallbackArgsRef = useRef<Record<string, unknown>>({});
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [displayMode, setDisplayMode] = useState<"inline" | "fullscreen">("inline");
  const [overrideMode, setOverrideMode] = useState<WidgetType | null>(null);
  const [showMaterialize, setShowMaterialize] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [copyFailedKey, setCopyFailedKey] = useState<string | null>(null);
  const [sortCol, setSortCol] = useState<string | null>(null);
  const [sortAsc, setSortAsc] = useState(false);
  const [previewKey, setPreviewKey] = useState<string>("line");
  const specTextareaRef = useRef<HTMLTextAreaElement | null>(null);
  const sqlTextareaRef = useRef<HTMLTextAreaElement | null>(null);

  const isStandalone = typeof window !== "undefined" && window.parent === window;

  const applyResult = useCallback((result: ToolResultLike, args?: Record<string, unknown>) => {
    if (result.isError) {
      const msg = (result.content ?? [])
        .map((c) => c.text)
        .filter(Boolean)
        .join(" ")
        .trim();
      setErrorMsg(msg || "查询执行失败");
      return;
    }
    setErrorMsg(null);
    setOverrideMode(null);
    setSortCol(null);
    setPayload(parseToolResult(result, args));
  }, []);

  const { app, isConnected } = useApp({
    appInfo: { name: "StudioSQLChart", version: "1.0.0" },
    capabilities: {},
    onAppCreated: (instance) => {
      instance.ontoolinput = (params) => {
        if (params.arguments && typeof params.arguments === "object") {
          fallbackArgsRef.current = params.arguments as Record<string, unknown>;
        }
      };
      instance.ontoolresult = (result) => {
        applyResult(result as ToolResultLike, fallbackArgsRef.current);
      };
      instance.onhostcontextchanged = (ctx) => {
        if (ctx.displayMode === "fullscreen" || ctx.displayMode === "inline") {
          setDisplayMode(ctx.displayMode);
        }
      };
    },
  });

  useEffect(() => {
    if (!isStandalone) return;
    const sample = STANDALONE_SAMPLES[previewKey];
    if (sample) applyResult(sample);
  }, [isStandalone, previewKey, applyResult]);

  const activeMode = overrideMode ?? payload.widget.type;
  const hasChartData =
    payload.rows.length > 0 && payload.widget.yFields.length > 0 && Boolean(payload.widget.xField);
  const isScalarMetric = payload.rows.length === 1 && payload.widget.yFields.length >= 1;
  const title = useMemo(() => deriveTitle(payload.widget, payload.columns), [payload]);

  const sortedRows = useMemo(() => {
    if (!sortCol) return payload.rows;
    return [...payload.rows].sort((a, b) => {
      const na = toNumber(a[sortCol]);
      const nb = toNumber(b[sortCol]);
      if (na !== null && nb !== null) return sortAsc ? na - nb : nb - na;
      return sortAsc
        ? String(a[sortCol] ?? "").localeCompare(String(b[sortCol] ?? ""), "zh-CN")
        : String(b[sortCol] ?? "").localeCompare(String(a[sortCol] ?? ""), "zh-CN");
    });
  }, [payload.rows, sortCol, sortAsc]);

  const colNames = useMemo(
    () =>
      payload.columns.length > 0
        ? payload.columns.map((c) => c.name)
        : payload.rows[0]
          ? Object.keys(payload.rows[0])
          : [],
    [payload.columns, payload.rows],
  );

  const inlineSql = payload.query?.sql?.trim() ?? "";

  const materializeSpec = useMemo(() => {
    const widget = materializeWidget(payload.widget, activeMode, title);
    return JSON.stringify(
      {
        query: payload.query,
        widget,
        columns: payload.columns,
      },
      null,
      2,
    );
  }, [payload, activeMode, title]);

  useEffect(() => {
    if (!app || isStandalone) return;
    const timer = window.setTimeout(() => {
      const measured = document.documentElement.scrollHeight || 360;
      app.sendSizeChanged({ height: Math.max(240, measured + 8) }).catch(() => undefined);
    }, 80);
    return () => window.clearTimeout(timer);
  }, [app, isStandalone, payload.rows.length, activeMode, showMaterialize, displayMode]);

  const trySyncExecCopy = (text: string): boolean => {
    try {
      const ta = document.createElement("textarea");
      ta.value = text;
      ta.setAttribute("readonly", "");
      ta.style.position = "fixed";
      ta.style.left = "0";
      ta.style.top = "0";
      ta.style.width = "16px";
      ta.style.height = "16px";
      ta.style.opacity = "0.01";
      ta.style.pointerEvents = "none";
      document.body.appendChild(ta);
      ta.focus({ preventScroll: true });
      ta.select();
      ta.setSelectionRange(0, text.length);
      const ok = document.execCommand("copy");
      document.body.removeChild(ta);
      return ok;
    } catch {
      return false;
    }
  };

  const copyText = async (key: string, text: string) => {
    setCopyFailedKey(null);
    // Run execCommand synchronously inside click activation before any await.
    let ok = trySyncExecCopy(text);
    if (!ok && navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        ok = true;
      } catch {
        ok = false;
      }
    }
    if (ok) {
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey(null), 1500);
    } else {
      setCopyFailedKey(key);
      const refEl = key === "spec" ? specTextareaRef.current : sqlTextareaRef.current;
      if (refEl) {
        refEl.focus({ preventScroll: true });
        refEl.select();
      }
    }
  };

  const downloadJsonSpec = () => {
    const blob = new Blob([materializeSpec], { type: "application/json;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "sql-chart-spec.json";
    link.click();
    URL.revokeObjectURL(url);
  };

  const handleToggleDisplayMode = async () => {
    if (!app) return;
    const next = displayMode === "fullscreen" ? "inline" : "fullscreen";
    try {
      const res = await app.requestDisplayMode({ mode: next });
      if (res.mode === "fullscreen" || res.mode === "inline") setDisplayMode(res.mode);
    } catch {
      // ignore unsupported
    }
  };

  const toggleSort = (col: string) => {
    if (sortCol === col) setSortAsc((p) => !p);
    else {
      setSortCol(col);
      setSortAsc(false);
    }
  };

  const modeButtons: Array<{ id: WidgetType; label: string; icon: typeof BarChart3; visible: boolean }> = [
    { id: "metric", label: "指标", icon: Hash, visible: isScalarMetric },
    { id: "bar", label: "柱图", icon: BarChart3, visible: hasChartData },
    { id: "line", label: "折线", icon: LineChartIcon, visible: hasChartData },
    { id: "pie", label: "饼图", icon: PieChartIcon, visible: hasChartData },
    { id: "table", label: "表格", icon: Table2, visible: payload.rows.length > 0 },
  ];

  return (
    <div className="bg-white p-3 text-slate-900 sm:p-4">
      <div className="mx-auto max-w-4xl rounded-xl border border-slate-200/90 bg-white shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-3.5 py-2.5">
          <div className="flex min-w-0 items-center gap-2">
            <span
              className={`h-2 w-2 shrink-0 rounded-full ${
                errorMsg ? "bg-rose-500" : payload.rows.length > 0 ? "bg-emerald-500" : "bg-amber-400"
              }`}
            />
            <h2 className="truncate text-sm font-semibold text-slate-800">{title}</h2>
            {payload.rows.length > 0 && (
              <span className="rounded-md bg-slate-100 px-1.5 py-0.5 text-[11px] font-medium text-slate-500 tabular-nums">
                {payload.rows.length} 条
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {isStandalone && (
              <select
                value={previewKey}
                onChange={(e) => setPreviewKey(e.target.value)}
                className="rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] text-slate-700 outline-none"
              >
                <option value="metric">指标卡</option>
                <option value="bar">柱图</option>
                <option value="line">折线图</option>
                <option value="pie">饼图</option>
                <option value="table">表格</option>
              </select>
            )}

            {payload.rows.length > 0 && (
              <div className="inline-flex rounded-md border border-slate-200 bg-slate-50 p-0.5">
                {modeButtons
                  .filter((b) => b.visible)
                  .map(({ id, label, icon: Icon }) => (
                    <button
                      key={id}
                      type="button"
                      title={label}
                      onClick={() => setOverrideMode(id)}
                      className={`inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition ${
                        activeMode === id
                          ? "bg-white text-indigo-600 shadow-xs"
                          : "text-slate-500 hover:text-slate-800"
                      }`}
                    >
                      <Icon className="h-3 w-3" />
                      <span className="hidden sm:inline">{label}</span>
                    </button>
                  ))}
              </div>
            )}

            {(payload.query || payload.rows.length > 0) && (
              <button
                type="button"
                onClick={() => setShowMaterialize((v) => !v)}
                className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition ${
                  showMaterialize
                    ? "border-indigo-200 bg-indigo-50 text-indigo-700"
                    : "border-slate-200 bg-white text-slate-600 hover:bg-slate-50"
                }`}
              >
                <Code2 className="h-3 w-3" />
                SQL / 物化
              </button>
            )}

            {payload.rows.length > 0 && (
              <button
                type="button"
                title="导出 CSV"
                onClick={() => exportRowsToCsv(sortedRows, colNames)}
                className="inline-flex items-center rounded-md border border-slate-200 bg-white p-1.5 text-slate-600 hover:bg-slate-50"
              >
                <Download className="h-3 w-3" />
              </button>
            )}

            {!isStandalone && (
              <button
                type="button"
                title={displayMode === "fullscreen" ? "收起" : "展开"}
                onClick={handleToggleDisplayMode}
                className="inline-flex items-center rounded-md border border-slate-200 bg-white p-1.5 text-slate-600 hover:bg-slate-50"
              >
                {displayMode === "fullscreen" ? (
                  <Minimize2 className="h-3 w-3" />
                ) : (
                  <Maximize2 className="h-3 w-3" />
                )}
              </button>
            )}
          </div>
        </div>

        {errorMsg && (
          <div className="m-3 flex items-center gap-2 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            <span>{errorMsg}</span>
          </div>
        )}

        <div className="p-3.5">
          {payload.rows.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-10 text-center text-xs text-slate-400">
              <BarChart3 className="mb-2 h-7 w-7 text-slate-300" />
              {isConnected || isStandalone ? "当前查询无匹配数据（0 条）" : "正在连接宿主..."}
            </div>
          ) : activeMode === "metric" && isScalarMetric ? (
            <div className="flex flex-wrap items-center justify-around gap-4 py-5">
              {payload.widget.yFields.map((key) => (
                <div key={key} className="text-center">
                  <div className="text-xs font-medium text-slate-500">{key}</div>
                  <div className="mt-1.5 text-4xl font-bold tracking-tight text-indigo-600 tabular-nums">
                    {formatCellValue(payload.rows[0][key], payload.widget.unit)}
                  </div>
                </div>
              ))}
            </div>
          ) : (activeMode === "bar" || activeMode === "line" || activeMode === "pie") && hasChartData ? (
            <EChartPanel rows={sortedRows} widget={payload.widget} mode={activeMode} />
          ) : (
            <div className="overflow-x-auto rounded-lg border border-slate-200/80">
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 bg-slate-50/80 text-slate-600">
                    {colNames.map((col) => (
                      <th
                        key={col}
                        onClick={() => toggleSort(col)}
                        className="cursor-pointer px-3 py-2 font-semibold whitespace-nowrap select-none hover:bg-slate-100"
                      >
                        <span className="inline-flex items-center gap-1">
                          {col}
                          <ArrowUpDown className="h-3 w-3 text-slate-400" />
                        </span>
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {sortedRows.map((row, idx) => (
                    <tr key={idx} className="hover:bg-slate-50/70">
                      {colNames.map((col) => (
                        <td key={col} className="px-3 py-2 whitespace-nowrap tabular-nums text-slate-700">
                          {formatCellValue(row[col])}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {showMaterialize && (
          <div className="space-y-3 border-t border-slate-200 bg-slate-50/80 p-3.5 text-xs">
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-slate-700">
                  执行 SQL{payload.query?.dialect ? `（${payload.query.dialect.toUpperCase()}）` : ""}
                </span>
                <button
                  type="button"
                  disabled={!inlineSql}
                  onClick={() => copyText("sql", inlineSql)}
                  className="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:bg-slate-100 disabled:opacity-40"
                >
                  {copiedKey === "sql" ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
                  {copiedKey === "sql" ? "已复制" : "复制 SQL"}
                </button>
              </div>
              <textarea
                ref={sqlTextareaRef}
                readOnly
                value={inlineSql}
                placeholder="SQL 已脱敏或不可用"
                onFocus={(e) => e.currentTarget.select()}
                rows={4}
                className="w-full rounded-lg bg-slate-900 p-2.5 font-mono text-[11px] leading-relaxed text-slate-100 outline-none focus:ring-1 focus:ring-blue-400"
              />
              {copyFailedKey === "sql" && (
                <div className="rounded border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-800">
                  宿主沙箱拦截了剪贴板自动写入，已为你全选上方 SQL，请直接按 Ctrl+C / Cmd+C 复制。
                </div>
              )}
            </div>

            <div className="space-y-1.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold text-slate-700">物化结构定义（query + widget + 列 Schema）</span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => copyText("spec", materializeSpec)}
                    className="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:bg-slate-100"
                  >
                    {copiedKey === "spec" ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
                    {copiedKey === "spec" ? "已复制" : "复制物化 JSON"}
                  </button>
                  <button
                    type="button"
                    onClick={downloadJsonSpec}
                    className="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:bg-slate-100"
                  >
                    <Download className="h-3 w-3" />
                    下载 JSON
                  </button>
                </div>
              </div>
              {copyFailedKey === "spec" && (
                <div className="rounded border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-[11px] text-amber-800">
                  宿主沙箱拦截了剪贴板自动写入，已为你全选下方 JSON，请按 Ctrl+C / Cmd+C 复制或点击「下载 JSON」。
                </div>
              )}
              <div className="flex flex-wrap gap-1.5">
                {payload.columns.map((c) => (
                  <span
                    key={c.name}
                    className="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-700"
                  >
                    <span className="font-mono font-medium">{c.name}</span>
                    <span className="text-[10px] opacity-70">{c.type}</span>
                  </span>
                ))}
              </div>
              <textarea
                ref={specTextareaRef}
                readOnly
                value={materializeSpec}
                onFocus={(e) => e.currentTarget.select()}
                rows={8}
                className="w-full rounded-lg border border-slate-200 bg-white p-2 font-mono text-[11px] leading-relaxed text-slate-700 outline-none focus:border-blue-400"
              />
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
