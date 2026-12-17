import { msg } from "./i18n.ts";

// Go statement templates decide which template inputs exist. Extract root `.name`
// references inside {{ ... }} actions so the editor never asks users to add them by hand.
export function templateFields(statement: string): string[] {
  if (!statement.includes("{{")) return [];
  const names: string[] = [];
  for (const action of statement.matchAll(/\{\{([\s\S]*?)\}\}/g)) {
    const expr = action[1].replace(/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`[^`]*`/g, " ");
    for (const match of expr.matchAll(/(?<![.\w])\.([A-Za-z_][A-Za-z0-9_]*)/g)) {
      const name = match[1];
      if (name !== "true" && name !== "false" && !names.includes(name)) names.push(name);
    }
  }
  return names;
}

// Preserve configured types, descriptions, defaults and allowed values by name,
// including configured templateParameters not directly interpolated in SQL (e.g. chart_type/title).
export function mergeTemplateFields(statement: string, existing: ToolParam[]): ToolParam[] {
  const byName = new Map(existing.map(field => [field.name, field]));
  const detected = templateFields(statement);
  const seen = new Set(detected);
  return [
    ...detected.map(name => byName.get(name) ?? { name, type: "string", description: "" }),
    ...existing.filter(field => field.name && !seen.has(field.name)),
  ];
}

export interface ToolParam {
  name: string;
  type: string;
  description?: string;
  default?: unknown;
  allowedValues?: unknown[];
  excludedValues?: unknown[];
  required?: boolean;
  secure?: boolean;
  valueFromParam?: string;
  items?: { type: string };
}

// Toolbox string constraints can be regular expressions. They are not closed enums.
export function literalChoices(field: ToolParam) {
  const values = field.allowedValues;
  if (field.secure || field.excludedValues?.length || !values?.length || values.some(v => typeof v === "object" ||
    (typeof v === "string" && /[.*+?^${}()|[\]\\]/.test(v)))) return [];
  return [...new Set(values)];
}

function typedValue(p: ToolParam, value: unknown) {
  if (p.type === "boolean") {
    if (value === true || value === "true") return true;
    if (value === false || value === "false") return false;
  } else if (p.type === "integer" || p.type === "float") {
    const n = Number(value);
    if (String(value).trim() && Number.isFinite(n) && (p.type !== "integer" || Number.isSafeInteger(n))) return n;
  } else return value;
  throw new Error(msg("请检查 {0} 的默认值和允许值类型", p.name));
}

// Convert text edits only at submission. Keep empty string defaults distinct from absent defaults.
export function templateConfig(templates: ToolParam[], bindings: ToolParam[]) {
  const names = [...templates, ...bindings].map(p => p.name.trim());
  if (names.some(name => !name) || new Set(names).size !== names.length) throw new Error(msg("参数名不能为空或重复"));
  return templates.map(p => {
    const next = { ...p };
    if (p.default != null) next.default = typedValue(p, p.default);
    if (p.allowedValues?.length) {
      next.allowedValues = p.allowedValues.map(v => typedValue(p, v));
      const choices = literalChoices(next);
      if (choices.length && next.default != null && !choices.includes(next.default)) {
        throw new Error(msg("{0} 的默认值不在允许值中", p.name));
      }
    }
    return next;
  });
}

export function debugFields(...groups: ToolParam[][]) {
  return groups.flat().filter(p => !p.valueFromParam).map(p => {
    const field = { ...p, required: p.required !== false && p.default == null };
    // An edit can temporarily contain an incomplete numeric value. Validate on submit.
    try {
      if (p.allowedValues) field.allowedValues = p.allowedValues.map(v => typedValue(p, v));
    } catch { field.allowedValues = undefined; }
    return field;
  });
}

export function querySQL(result: unknown) {
  const query = (result as { structuredContent?: { query?: { sql?: unknown } } } | null)?.structuredContent?.query;
  return typeof query?.sql === "string" ? query.sql : "";
}
