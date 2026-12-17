import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import { useApp } from "@modelcontextprotocol/ext-apps/react";
import type { AppComponentSpec, AppTemplateConfig } from "@toolbox-studio/shared";
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Line,
  LineChart,
  Pie,
  PieChart,
  XAxis,
  YAxis,
} from "recharts";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { chartData, extractRows, parseToolResultPayload, pieSlices, type Row } from "./template";
import "./renderer.css";

const Chinese = createContext(false);
const SERIES_COLORS = ["var(--chart-1)", "var(--chart-2)", "var(--chart-3)", "var(--chart-4)", "var(--chart-5)"];

function readEmbeddedConfig(): AppTemplateConfig {
  const el = document.getElementById("toolbox-app-config");
  if (el?.textContent) {
    try { return JSON.parse(el.textContent) as AppTemplateConfig; } catch { /* invalid inline JSON */ }
  }
  return { title: "Toolbox Studio MCP App", components: [{ id: "default-table", type: "table" }] };
}

function formatValue(value: unknown, chinese: boolean) {
  if (typeof value === "number" && Number.isFinite(value)) {
    return new Intl.NumberFormat(chinese ? "zh-CN" : "en-US", { maximumFractionDigits: 2 }).format(value);
  }
  return value === null || value === undefined ? "—" : String(value);
}

function compactNumber(value: number) {
  return new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 }).format(value);
}

function MetricCardsView({ spec, rows }: { spec: AppComponentSpec; rows: Row[] }) {
  const chinese = useContext(Chinese);
  const first = rows[0] ?? {};
  const metrics: NonNullable<AppComponentSpec["metrics"]> = spec.metrics?.length
    ? spec.metrics : Object.keys(first).slice(0, 4).map(key => ({ label: key, field: key }));
  if (!rows.length) return <p className="py-4 text-center text-xs text-muted-foreground">{chinese ? "暂无数据" : "No data"}</p>;
  return <div className="grid grid-cols-[repeat(auto-fit,minmax(130px,1fr))] gap-3">
    {metrics.map(metric => <Card key={metric.field} className="gap-1 py-3 shadow-none">
      <CardContent className="space-y-1 px-3">
        <div className="break-words text-xs text-muted-foreground">{metric.label || metric.field}</div>
        <div className="break-words text-xl font-semibold tabular-nums">
          {metric.prefix ?? ""}{formatValue(first[metric.field], chinese)}{metric.suffix ?? ""}
        </div>
      </CardContent>
    </Card>)}
  </div>;
}

function TableView({ spec, rows, filter }: { spec: AppComponentSpec; rows: Row[]; filter: string }) {
  const chinese = useContext(Chinese);
  const columns = useMemo(() => {
    if (spec.columns?.length) return spec.columns;
    const keys = new Set<string>();
    rows.slice(0, 20).forEach(row => Object.keys(row).forEach(key => keys.add(key)));
    return Array.from(keys);
  }, [spec.columns, rows]);
  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return q ? rows.filter(row => JSON.stringify(row).toLowerCase().includes(q)) : rows;
  }, [rows, filter]);
  return <Table>
    <TableHeader><TableRow>{columns.map(column => <TableHead key={column}>{column}</TableHead>)}</TableRow></TableHeader>
    <TableBody>{filtered.length === 0 ? <TableRow><TableCell colSpan={Math.max(columns.length, 1)} className="py-4 text-center text-muted-foreground">{chinese ? "没有匹配的行" : "No matching rows"}</TableCell></TableRow> :
      filtered.map((row, index) => <TableRow key={index}>{columns.map(column => <TableCell key={column} className="font-mono">{formatValue(row[column], chinese)}</TableCell>)}</TableRow>)}</TableBody>
  </Table>;
}

function ChartView({ spec, rows }: { spec: AppComponentSpec; rows: Row[] }) {
  const chinese = useContext(Chinese);
  const data = chartData(spec, rows);
  if (!data.labels.length || !data.series.length) return <p className="py-4 text-center text-xs text-muted-foreground">{chinese ? "暂无数据点" : "No data points"}</p>;
  const series = data.series.map((item, index) => ({ ...item, id: `series_${index}`, color: SERIES_COLORS[index % SERIES_COLORS.length] }));
  const config: ChartConfig = Object.fromEntries(series.map(item => [item.id, { label: item.key, color: item.color }]));
  const chartRows = data.labels.map((label, index) => Object.fromEntries([
    ["__label", label],
    ...series.map(item => [item.id, item.values[index] ?? 0]),
  ]));
  const stacked = spec.stacked && spec.type === "bar_chart" && series.length > 1;
  return <ChartContainer config={config} className="aspect-auto h-[220px] w-full">
    {spec.type === "bar_chart" ? <BarChart data={chartRows} margin={{ left: 4, right: 8, top: 8, bottom: 4 }}>
      <CartesianGrid vertical={false} />
      <XAxis dataKey="__label" tickLine={false} axisLine={false} tickFormatter={(value: string) => value.slice(0, 10)} />
      <YAxis tickLine={false} axisLine={false} tickFormatter={(value: number) => compactNumber(value)} />
      <ChartTooltip content={<ChartTooltipContent />} />
      {series.length > 1 && <ChartLegend content={<ChartLegendContent />} />}
      {series.map(item => <Bar key={item.id} dataKey={item.id} fill={`var(--color-${item.id})`} stackId={stacked ? "stack" : undefined} radius={stacked ? 0 : [3, 3, 0, 0]} />)}
    </BarChart> : <LineChart data={chartRows} margin={{ left: 4, right: 8, top: 8, bottom: 4 }}>
      <CartesianGrid vertical={false} />
      <XAxis dataKey="__label" tickLine={false} axisLine={false} tickFormatter={(value: string) => value.slice(0, 10)} />
      <YAxis tickLine={false} axisLine={false} tickFormatter={(value: number) => compactNumber(value)} />
      <ChartTooltip content={<ChartTooltipContent />} />
      {series.length > 1 && <ChartLegend content={<ChartLegendContent />} />}
      {series.map(item => <Line key={item.id} dataKey={item.id} type="monotone" stroke={`var(--color-${item.id})`} strokeWidth={2.5} dot={data.labels.length <= 16} />)}
    </LineChart>}
  </ChartContainer>;
}

function PieView({ spec, rows }: { spec: AppComponentSpec; rows: Row[] }) {
  const chinese = useContext(Chinese);
  const slices = pieSlices(spec, rows);
  const total = slices.reduce((sum, slice) => sum + slice.value, 0);
  if (!total) return <p className="py-4 text-center text-xs text-muted-foreground">{chinese ? "暂无数据点" : "No data points"}</p>;
  const config: ChartConfig = { value: { label: chinese ? "数值" : "Value", color: SERIES_COLORS[0] } };
  return <div className="flex flex-wrap items-center gap-4">
    <ChartContainer config={config} className="mx-auto aspect-square h-[180px] w-[180px] flex-none">
      <PieChart>
        <ChartTooltip content={<ChartTooltipContent nameKey="label" />} />
        <Pie data={slices} dataKey="value" nameKey="label" innerRadius={0} outerRadius="92%">
          {slices.map((slice, index) => <Cell key={slice.label + index} fill={SERIES_COLORS[index % SERIES_COLORS.length]} />)}
        </Pie>
      </PieChart>
    </ChartContainer>
    <div className="grid min-w-[150px] flex-1 gap-1.5 text-xs">
      {slices.map((slice, index) => <div key={slice.label + index} className="flex items-center gap-2">
        <span className="size-2 shrink-0 rounded-sm" style={{ background: SERIES_COLORS[index % SERIES_COLORS.length] }} />
        <span className="min-w-0 truncate">{slice.label}</span>
        <Badge variant="secondary" className="ml-auto tabular-nums">{((slice.value / total) * 100).toFixed(1)}%</Badge>
      </div>)}
    </div>
  </div>;
}

function ComponentView({ spec, rows, filter }: { spec: AppComponentSpec; rows: Row[]; filter: string }) {
  if (spec.type === "metric_cards") return <MetricCardsView spec={spec} rows={rows} />;
  if (spec.type === "pie_chart") return <PieView spec={spec} rows={rows} />;
  if (spec.type === "bar_chart" || spec.type === "line_chart") return <ChartView spec={spec} rows={rows} />;
  return <TableView spec={spec} rows={rows} filter={filter} />;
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
    onAppCreated: createdApp => {
      createdApp.ontoolresult = result => setRawData(parseToolResultPayload(result));
    },
  });

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      const message = event.data;
      if (!message || typeof message !== "object") return;
      if (event.source === window.parent && message.method === "studio/language") setChinese(message.locale === "zh-CN");
      if (message.method === "ui/notifications/tool-result" && message.params) setRawData(parseToolResultPayload(message.params));
      if (message.method === "studio/update-config" && message.params) setConfig(message.params as AppTemplateConfig);
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  const handleAction = async (toolName: string, paramName?: string) => {
    if (!app || !isConnected) return;
    setCalling(true);
    try {
      const args = paramName && paramInput.trim() ? { [paramName]: paramInput.trim() } : {};
      const result = await app.callServerTool({ name: toolName, arguments: args });
      setRawData(parseToolResultPayload(result));
    } finally { setCalling(false); }
  };

  return <div className="min-h-screen bg-background p-4 text-foreground">
    <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 className="text-base font-semibold">{config.title}</h2>
        {config.subtitle && <p className="mt-0.5 text-xs text-muted-foreground">{config.subtitle}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Input className="h-8 w-40 text-xs" value={filter} onChange={event => setFilter(event.target.value)} placeholder={chinese ? "筛选行…" : "Filter rows…"} />
        {config.actions?.map(action => <div key={action.toolName} className="flex items-center gap-1">
          {action.paramName && <Input className="h-8 w-28 text-xs" value={paramInput} onChange={event => setParamInput(event.target.value)} placeholder={action.paramName} />}
          <Button size="sm" onClick={() => void handleAction(action.toolName, action.paramName)} disabled={!isConnected || calling}>
            {calling ? (chinese ? "执行中…" : "Running…") : action.label}
          </Button>
        </div>)}
      </div>
    </div>
    {rawData === null ? <div className="rounded-lg border border-dashed bg-card p-6 text-center text-sm text-muted-foreground">
      {chinese ? "等待 MCP 工具返回结果…" : "Waiting for MCP tool result…"}
    </div> : <Chinese.Provider value={chinese}>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">{(config.components ?? []).map(component => <Card key={component.id} className={component.width === "half" ? "min-w-0 shadow-none" : "min-w-0 shadow-none sm:col-span-2"}>
        {component.title && <CardHeader className="pb-0"><CardTitle className="text-xs">{component.title}</CardTitle></CardHeader>}
        <CardContent className="min-w-0">
          <ComponentView spec={component} rows={extractRows(rawData, component.dataPath ?? config.dataPath)} filter={filter} />
        </CardContent>
      </Card>)}</div>
    </Chinese.Provider>}
  </div>;
}

createRoot(document.getElementById("root")!).render(<AppRenderer />);
