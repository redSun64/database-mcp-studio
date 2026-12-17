import type { AppComponentSpec } from "@toolbox-studio/shared";

export type Row = Record<string, unknown>;

export function extractRows(data: unknown, path?: string): Row[] {
  let cur = data;
  if (path) {
    for (const part of path.split(".")) {
      if (cur && typeof cur === "object" && part in cur) cur = (cur as Row)[part];
      else { cur = undefined; break; }
    }
  } else if (cur && typeof cur === "object" && !Array.isArray(cur) && Array.isArray((cur as Row).rows)) {
    // Most SQL tools expose structuredContent.rows. Use it by default without
    // forcing every template to repeat dataPath: "rows".
    cur = (cur as Row).rows;
  }
  if (Array.isArray(cur)) return cur.map(row => row && typeof row === "object" && !Array.isArray(row) ? row as Row : { value: row });
  if (cur && typeof cur === "object") return [cur as Row];
  if (cur !== undefined && cur !== null) return [{ value: cur }];
  return [];
}

export function parseToolResultPayload(params: unknown): unknown {
  if (!params || typeof params !== "object") return params;
  const payload = params as { structuredContent?: unknown; content?: Array<{ type?: string; text?: string }> };
  if (payload.structuredContent !== undefined) return payload.structuredContent;
  if (Array.isArray(payload.content)) {
    const parsed = payload.content.map(item => {
      if (item?.type !== "text" || typeof item.text !== "string") return item;
      try { return JSON.parse(item.text); } catch { return { text: item.text }; }
    });
    return parsed.length === 1 ? parsed[0] : parsed;
  }
  return params;
}

export function seriesKeys(spec: AppComponentSpec) {
  return spec.yFields?.length ? spec.yFields : spec.yField ? [spec.yField] : [];
}

export function chartData(spec: AppComponentSpec, rows: Row[]) {
  const sample = rows.slice(0, 24);
  const xKey = spec.xField?.trim() ?? "";
  const keys = seriesKeys(spec);
  if (!xKey || !keys.length) return { xKey, labels: [], series: [] };
  return {
    xKey,
    labels: sample.map(row => String(row[xKey] ?? "")),
    series: keys.map(key => ({ key, values: sample.map(row => Number(row[key] ?? 0) || 0) })),
  };
}

export function pieSlices(spec: AppComponentSpec, rows: Row[]) {
  const data = chartData(spec, rows);
  const values = data.series[0]?.values ?? [];
  const slices = data.labels.map((label, index) => ({ label, value: Math.max(0, values[index] ?? 0) }))
    .filter(slice => slice.value > 0);
  if (slices.length <= 8) return slices;
  const head = slices.slice(0, 7);
  const rest = slices.slice(7).reduce((sum, slice) => sum + slice.value, 0);
  return [...head, { label: "Other", value: rest }];
}
