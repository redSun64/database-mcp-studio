import { useEffect, useRef } from "react";
import * as echarts from "echarts/core";
import { BarChart, LineChart, PieChart } from "echarts/charts";
import {
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import type { EChartsCoreOption } from "echarts/core";
import { toNumber, type RowRecord, type WidgetHint } from "../lib/mcpData";

echarts.use([
  BarChart,
  LineChart,
  PieChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  CanvasRenderer,
]);

const PALETTE = ["#4f46e5", "#10b981", "#f59e0b", "#ef4444", "#0ea5e9", "#8b5cf6"];

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

interface Props {
  rows: RowRecord[];
  widget: WidgetHint;
  mode: "bar" | "line" | "pie";
}

export function EChartPanel({ rows, widget, mode }: Props) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const chartRef = useRef<echarts.ECharts | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;
    const instance = echarts.init(el, undefined, { renderer: "canvas" });
    chartRef.current = instance;
    const ro = new ResizeObserver(() => instance.resize());
    ro.observe(el);
    return () => {
      ro.disconnect();
      instance.dispose();
      chartRef.current = null;
    };
  }, []);

  useEffect(() => {
    const chart = chartRef.current;
    if (!chart || rows.length === 0) return;

    const xKey = widget.xField || Object.keys(rows[0])[0];
    const yKeys = widget.yFields.length > 0 ? widget.yFields : [];
    const unit = widget.unit;
    const unitSuffix = unit === "%" ? "%" : unit ? ` ${unit}` : "";
    const categories = rows.map((r) => String(r[xKey] ?? "—"));

    let option: EChartsCoreOption;

    if (mode === "pie") {
      const yKey = yKeys[0];
      const pieData = rows
        .map((r, i) => ({
          name: categories[i],
          value: toNumber(yKey ? r[yKey] : 1) ?? 0,
        }))
        .filter((d) => d.value > 0);

      option = {
        color: PALETTE,
        tooltip: {
          trigger: "item",
          backgroundColor: "rgba(15, 23, 42, 0.92)",
          borderWidth: 0,
          textStyle: { color: "#f8fafc", fontSize: 12 },
          formatter: (params: unknown) => {
            const p = params as { name?: unknown; seriesName?: unknown; value?: unknown; percent?: unknown };
            const name = escapeHtml(String(p.name ?? "—"));
            const seriesName = escapeHtml(String(p.seriesName ?? yKey ?? "数值"));
            const value = escapeHtml(String(p.value ?? ""));
            const suffix = escapeHtml(unitSuffix);
            const percent = escapeHtml(String(p.percent ?? 0));
            return `${name}<br/>${seriesName}: <b>${value}</b>${suffix} (${percent}%)`;
          },
        },
        legend: {
          type: "scroll",
          bottom: 0,
          textStyle: { color: "#475569", fontSize: 12 },
        },
        series: [
          {
            name: yKey ?? "占比",
            type: "pie",
            radius: ["45%", "72%"],
            center: ["50%", "44%"],
            itemStyle: { borderRadius: 6, borderColor: "#ffffff", borderWidth: 2 },
            label: { show: true, color: "#334155", fontSize: 11, formatter: "{b}: {d}%" },
            data: pieData,
          },
        ],
      };
    } else if (mode === "line") {
      option = {
        color: PALETTE,
        tooltip: {
          trigger: "axis",
          backgroundColor: "rgba(15, 23, 42, 0.92)",
          borderWidth: 0,
          textStyle: { color: "#f8fafc", fontSize: 12 },
          valueFormatter: (value: unknown) => `${value}${unitSuffix}`,
        },
        legend: yKeys.length > 1 ? { top: 0, textStyle: { color: "#475569", fontSize: 12 } } : undefined,
        grid: {
          left: 16,
          right: 20,
          top: yKeys.length > 1 ? 36 : 16,
          bottom: categories.length > 10 ? 44 : 24,
          containLabel: true,
        },
        xAxis: {
          type: "category",
          boundaryGap: false,
          data: categories,
          axisLine: { lineStyle: { color: "#e2e8f0" } },
          axisLabel: { color: "#64748b", fontSize: 11 },
        },
        yAxis: {
          type: "value",
          name: unit || undefined,
          splitLine: { lineStyle: { color: "#f1f5f9", type: "dashed" } },
          axisLabel: { color: "#64748b", fontSize: 11, formatter: (v: number) => `${v}${unitSuffix}` },
        },
        dataZoom: categories.length > 12 ? [{ type: "inside" }, { type: "slider", height: 16, bottom: 4 }] : undefined,
        series: yKeys.map((key, idx) => {
          const c = PALETTE[idx % PALETTE.length];
          return {
            name: key,
            type: "line",
            smooth: 0.35,
            symbolSize: 7,
            lineStyle: { width: 2.5 },
            areaStyle: {
              color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                { offset: 0, color: `${c}2e` },
                { offset: 1, color: `${c}04` },
              ]),
            },
            data: rows.map((r) => toNumber(r[key]) ?? 0),
          };
        }),
      };
    } else {
      option = {
        color: PALETTE,
        tooltip: {
          trigger: "axis",
          axisPointer: { type: "shadow" },
          backgroundColor: "rgba(15, 23, 42, 0.92)",
          borderWidth: 0,
          textStyle: { color: "#f8fafc", fontSize: 12 },
          valueFormatter: (value: unknown) => `${value}${unitSuffix}`,
        },
        legend: yKeys.length > 1 ? { top: 0, textStyle: { color: "#475569", fontSize: 12 } } : undefined,
        grid: {
          left: 16,
          right: 20,
          top: yKeys.length > 1 ? 36 : 16,
          bottom: categories.length > 10 ? 48 : 24,
          containLabel: true,
        },
        xAxis: {
          type: "category",
          data: categories,
          axisLine: { lineStyle: { color: "#e2e8f0" } },
          axisLabel: {
            color: "#475569",
            fontSize: 11,
            interval: 0,
            rotate: categories.length > 6 ? 20 : 0,
          },
        },
        yAxis: {
          type: "value",
          name: unit || undefined,
          splitLine: { lineStyle: { color: "#f1f5f9", type: "dashed" } },
          axisLabel: { color: "#64748b", fontSize: 11, formatter: (v: number) => `${v}${unitSuffix}` },
        },
        dataZoom: categories.length > 12 ? [{ type: "inside" }, { type: "slider", height: 16, bottom: 4 }] : undefined,
        series: yKeys.map((key) => ({
          name: key,
          type: "bar",
          barMaxWidth: 34,
          itemStyle: { borderRadius: [4, 4, 0, 0] },
          data: rows.map((r) => toNumber(r[key]) ?? 0),
        })),
      };
    }

    chart.setOption(option, true);
  }, [rows, widget, mode]);

  return <div ref={hostRef} className="h-[290px] w-full" />;
}
