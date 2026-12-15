import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import { useApp } from "@modelcontextprotocol/ext-apps/react";
import type { AppComponentSpec, AppTemplateConfig } from "@toolbox-studio/shared";

const Chinese = createContext(false);

function readEmbeddedConfig(): AppTemplateConfig {
  const el = document.getElementById("toolbox-app-config");
  if (el?.textContent) {
    try {
      return JSON.parse(el.textContent) as AppTemplateConfig;
    } catch {
      // ignore invalid inline JSON
    }
  }
  return {
    title: "Toolbox Studio MCP App",
    components: [{ id: "default-table", type: "table", title: undefined }],
  };
}

function extractRows(data: unknown, path?: string): Record<string, unknown>[] {
  let cur: unknown = data;
  if (path) {
    for (const part of path.split(".")) {
      if (cur && typeof cur === "object" && part in (cur as Record<string, unknown>)) {
        cur = (cur as Record<string, unknown>)[part];
      } else {
        cur = undefined;
        break;
      }
    }
  }
  if (Array.isArray(cur)) {
    return cur.map((r) => (r && typeof r === "object" ? (r as Record<string, unknown>) : { value: r }));
  }
  if (cur && typeof cur === "object") {
    return [cur as Record<string, unknown>];
  }
  if (cur !== undefined && cur !== null) {
    return [{ value: cur }];
  }
  return [];
}

function parseToolResultPayload(params: unknown): unknown {
  if (!params || typeof params !== "object") return params;
  const p = params as {
    structuredContent?: unknown;
    content?: Array<{ type?: string; text?: string }>;
  };
  if (p.structuredContent !== undefined) return p.structuredContent;
  if (Array.isArray(p.content)) {
    const parsedItems: unknown[] = [];
    for (const item of p.content) {
      if (item?.type === "text" && typeof item.text === "string") {
        try {
          parsedItems.push(JSON.parse(item.text));
        } catch {
          parsedItems.push({ text: item.text });
        }
      }
    }
    return parsedItems.length === 1 ? parsedItems[0] : parsedItems;
  }
  return params;
}

function MetricCardsView({ spec, rows }: { spec: AppComponentSpec; rows: Record<string, unknown>[] }) {
  const first = rows[0] ?? {};
  const metrics: NonNullable<AppComponentSpec["metrics"]> =
    spec.metrics && spec.metrics.length > 0
      ? spec.metrics
      : Object.keys(first)
          .slice(0, 4)
          .map((k) => ({ label: k, field: k }));

  return (
    <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 12 }}>
      {metrics.map((m) => (
        <div
          key={m.field}
          style={{
            border: "1px solid #e2e8f0",
            borderRadius: 8,
            padding: 12,
            background: "#ffffff",
          }}
        >
          <div style={{ fontSize: 11, color: "#64748b", marginBottom: 4 }}>{m.label}</div>
          <div style={{ fontSize: 20, fontWeight: 600, fontVariantNumeric: "tabular-nums" }}>
            {m.prefix ?? ""}
            {first[m.field] !== undefined ? String(first[m.field]) : "—"}
            {m.suffix ?? ""}
          </div>
        </div>
      ))}
    </div>
  );
}

function TableView({
  spec,
  rows,
  filter,
}: {
  spec: AppComponentSpec;
  rows: Record<string, unknown>[];
  filter: string;
}) {
  const chinese = useContext(Chinese);
  const cols = useMemo(() => {
    if (spec.columns && spec.columns.length > 0) return spec.columns;
    const set = new Set<string>();
    rows.slice(0, 20).forEach((r) => Object.keys(r).forEach((k) => set.add(k)));
    return Array.from(set);
  }, [spec.columns, rows]);

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((r) => JSON.stringify(r).toLowerCase().includes(q));
  }, [rows, filter]);

  return (
    <div style={{ overflowX: "auto", border: "1px solid #e2e8f0", borderRadius: 8, background: "#fff" }}>
      <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
        <thead>
          <tr style={{ background: "#f8fafc", borderBottom: "1px solid #e2e8f0", textAlign: "left" }}>
            {cols.map((c) => (
              <th key={c} style={{ padding: "8px 10px", fontWeight: 600, color: "#475569" }}>
                {c}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {filtered.length === 0 ? (
            <tr>
              <td colSpan={Math.max(cols.length, 1)} style={{ padding: 16, textAlign: "center", color: "#94a3b8" }}>
                {chinese ? "没有匹配的行" : "No matching rows"}
              </td>
            </tr>
          ) : (
            filtered.map((r, idx) => (
              <tr key={idx} style={{ borderBottom: "1px solid #f1f5f9" }}>
                {cols.map((c) => (
                  <td key={c} style={{ padding: "7px 10px", fontFamily: "ui-monospace, monospace" }}>
                    {r[c] === null || r[c] === undefined ? "—" : String(r[c])}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}

function ChartView({ spec, rows }: { spec: AppComponentSpec; rows: Record<string, unknown>[] }) {
  const chinese = useContext(Chinese);
  const xKey = spec.xField || Object.keys(rows[0] ?? {})[0] || "x";
  const yKey = spec.yField || Object.keys(rows[0] ?? {})[1] || "y";
  const points = rows.slice(0, 24).map((r) => ({
    label: String(r[xKey] ?? ""),
    value: Number(r[yKey] ?? 0) || 0,
  }));
  const maxVal = Math.max(...points.map((p) => p.value), 1);
  const w = 520;
  const h = 180;
  const pad = 28;

  return (
    <div style={{ border: "1px solid #e2e8f0", borderRadius: 8, padding: 12, background: "#fff" }}>
      {spec.title && <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 8 }}>{spec.title}</div>}
      {points.length === 0 ? (
        <div style={{ fontSize: 12, color: "#94a3b8" }}>{chinese ? "暂无数据点" : "No data points"}</div>
      ) : (
        <svg viewBox={`0 0 ${w} ${h}`} style={{ width: "100%", height: 180 }}>
          <line x1={pad} y1={h - pad} x2={w - 10} y2={h - pad} stroke="#cbd5e1" />
          {spec.type === "bar_chart" ? (
            points.map((pt, i) => {
              const slot = (w - pad - 20) / points.length;
              const barW = Math.max(8, slot * 0.65);
              const barH = ((h - pad * 2) * pt.value) / maxVal;
              const x = pad + i * slot + (slot - barW) / 2;
              const y = h - pad - barH;
              return (
                <g key={i}>
                  <rect x={x} y={y} width={barW} height={barH} rx={3} fill="#0f766e" />
                  <text x={x + barW / 2} y={h - 10} fontSize={10} textAnchor="middle" fill="#64748b">
                    {pt.label.slice(0, 8)}
                  </text>
                </g>
              );
            })
          ) : (
            <>
              <polyline
                fill="none"
                stroke="#0f766e"
                strokeWidth={2.5}
                points={points
                  .map((pt, i) => {
                    const x = pad + (i * (w - pad - 20)) / Math.max(points.length - 1, 1);
                    const y = h - pad - ((h - pad * 2) * pt.value) / maxVal;
                    return `${x},${y}`;
                  })
                  .join(" ")}
              />
              {points.map((pt, i) => {
                const x = pad + (i * (w - pad - 20)) / Math.max(points.length - 1, 1);
                const y = h - pad - ((h - pad * 2) * pt.value) / maxVal;
                return (
                  <g key={i}>
                    <circle cx={x} cy={y} r={3.5} fill="#0f766e" />
                    <text x={x} y={h - 10} fontSize={10} textAnchor="middle" fill="#64748b">
                      {pt.label.slice(0, 8)}
                    </text>
                  </g>
                );
              })}
            </>
          )}
        </svg>
      )}
    </div>
  );
}

function AppRenderer() {
  const [chinese, setChinese] = useState(() => /^zh/i.test(navigator.language));
  useEffect(() => { document.documentElement.lang = chinese ? "zh-CN" : "en"; }, [chinese]);
  const [config, setConfig] = useState<AppTemplateConfig>(() => readEmbeddedConfig());
  const [rawData, setRawData] = useState<unknown>(null);
  const [filter, setFilter] = useState("");
  const [paramInput, setParamInput] = useState("");
  const [calling, setCalling] = useState(false);

  const { app, isConnected } = useApp({
    appInfo: { name: "ToolboxStudioRenderer", version: "1.0.0" },
    capabilities: {},
    onAppCreated: (createdApp) => {
      createdApp.ontoolresult = (result) => {
        setRawData(parseToolResultPayload(result));
      };
    },
  });

  // Also accept direct postMessage notifications from Studio preview or lightweight hosts.
  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const msg = ev.data;
      if (!msg || typeof msg !== "object") return;
      if (ev.source === window.parent && msg.method === "studio/language") {
        setChinese(msg.locale === "zh-CN");
      }
      if (msg.method === "ui/notifications/tool-result" && msg.params) {
        setRawData(parseToolResultPayload(msg.params));
      }
      if (msg.method === "studio/update-config" && msg.params) {
        setConfig(msg.params as AppTemplateConfig);
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  const handleAction = async (toolName: string, paramName?: string) => {
    if (!app || !isConnected) return;
    setCalling(true);
    try {
      const args = paramName && paramInput.trim() ? { [paramName]: paramInput.trim() } : {};
      const res = await app.callServerTool({ name: toolName, arguments: args });
      setRawData(parseToolResultPayload(res));
    } finally {
      setCalling(false);
    }
  };

  return (
    <div style={{ fontFamily: "system-ui, sans-serif", padding: 16, background: "#f8fafc", minHeight: "100vh", color: "#0f172a" }}>
      <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8, marginBottom: 14 }}>
        <div>
          <h2 style={{ fontSize: 16, fontWeight: 600, margin: 0 }}>{config.title}</h2>
          {config.subtitle && <p style={{ fontSize: 12, color: "#64748b", margin: "2px 0 0" }}>{config.subtitle}</p>}
        </div>
        <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={chinese ? "筛选行…" : "Filter rows…"}
            style={{ height: 30, borderRadius: 6, border: "1px solid #cbd5e1", padding: "0 8px", fontSize: 12 }}
          />
          {config.actions?.map((act) => (
            <div key={act.toolName} style={{ display: "flex", gap: 4 }}>
              {act.paramName && (
                <input
                  value={paramInput}
                  onChange={(e) => setParamInput(e.target.value)}
                  placeholder={act.paramName}
                  style={{ height: 30, width: 100, borderRadius: 6, border: "1px solid #cbd5e1", padding: "0 8px", fontSize: 12 }}
                />
              )}
              <button
                onClick={() => handleAction(act.toolName, act.paramName)}
                disabled={!isConnected || calling}
                style={{
                  height: 30,
                  borderRadius: 6,
                  border: "none",
                  background: "#0f766e",
                  color: "#fff",
                  padding: "0 10px",
                  fontSize: 12,
                  cursor: "pointer",
                }}
              >
                {calling ? (chinese ? "执行中…" : "Running…") : act.label}
              </button>
            </div>
          ))}
        </div>
      </div>

      {rawData === null ? (
        <div style={{ border: "1px dashed #cbd5e1", borderRadius: 8, padding: 24, textAlign: "center", fontSize: 13, color: "#64748b", background: "#fff" }}>
          {chinese ? "等待 MCP 工具返回结果…" : "Waiting for MCP tool result…"}
        </div>
      ) : (
        <Chinese.Provider value={chinese}>
        <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
          {config.components.map((comp) => {
            const rows = extractRows(rawData, comp.dataPath ?? config.dataPath);
            if (comp.type === "metric_cards") {
              return <MetricCardsView key={comp.id} spec={comp} rows={rows} />;
            }
            if (comp.type === "bar_chart" || comp.type === "line_chart") {
              return <ChartView key={comp.id} spec={comp} rows={rows} />;
            }
            return <TableView key={comp.id} spec={comp} rows={rows} filter={filter} />;
          })}
        </div>
        </Chinese.Provider>
      )}
    </div>
  );
}

createRoot(document.getElementById("root")!).render(<AppRenderer />);
