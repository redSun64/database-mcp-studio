import { msg } from "./i18n.ts";
// Studio debug returns the native tool result, not necessarily an MCP envelope.
// Describe observed JSON values only; SQL types and nullability are not implied.
function record(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function jsonType(value: unknown) {
  if (value === null) return "null";
  if (Array.isArray(value)) return "array";
  return typeof value;
}

export function outputFields(result: unknown) {
  const data = record(result) && record(result.structuredContent) ? result.structuredContent : result;
  const rows = record(data) && Array.isArray(data.rows) ? data.rows : data;
  if (rows == null || (Array.isArray(rows) && !rows.length)) return { fields: [], note: msg("本次没有返回数据，无法推断字段。") };
  const sample = Array.isArray(rows) ? rows.slice(0, 50) : [rows];
  if (!sample.every(record)) {
    const types = [...new Set(sample.map(jsonType))].join(" | ");
    return { fields: [], note: msg("返回类型：") + (Array.isArray(rows) ? "array<" + types + ">" : types) };
  }

  const observed = new Map<string, Set<string>>();
  for (const row of sample) {
    for (const [key, value] of Object.entries(row)) {
      if (!observed.has(key)) observed.set(key, new Set());
      observed.get(key)!.add(jsonType(value));
    }
  }
  const fields = Array.from(observed, ([name, types]) => ({ name, type: [...types].join(" | ") }));
  const note = fields.length
    ? (Array.isArray(rows) ? msg("取前 ") + sample.length + msg(" 行") : msg("根据返回对象")) + msg("推断，仅供参考。")
    : msg("返回对象没有字段。");
  return { fields, note };
}
