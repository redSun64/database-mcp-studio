import { msg } from "@/lib/i18n";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";

import { literalChoices, type ToolParam } from "@/lib/tool-inputs";

export type ArgumentField = ToolParam;

export function schemaFields(schema?: Record<string, unknown>): ArgumentField[] {
  if (!schema?.properties || typeof schema.properties !== "object") return [];
  return Object.entries(schema.properties).map(([name, property]) => ({
    name,
    type: typeof property?.type === "string" ? property.type : "json",
    description: typeof property?.description === "string" ? property.description : "",
    default: property?.default,
    allowedValues: Array.isArray(property?.enum) ? property.enum : undefined,
    items: property?.items,
    required: Array.isArray(schema.required) && schema.required.includes(name),
  }));
}

export function parseArgs(raw: string): Record<string, unknown> {
  let result;
  try { result = JSON.parse(raw.trim() || "{}"); }
  catch { throw new Error(msg("参数 JSON 格式错误，请检查引号和逗号")); }
  if (!result || Array.isArray(result) || typeof result !== "object") throw new Error(msg("调用参数必须是 JSON 对象"));
  return result;
}

export function Arguments({ fields, raw, setRaw }: {
  fields: ArgumentField[]; raw: string; setRaw: (value: string) => void;
}) {
  const [json, setJson] = useState(false);
  let values: Record<string, unknown> = {};
  let error = "";
  try { values = parseArgs(raw); } catch (e) { error = (e as Error).message; }
  const simple = fields.length > 0 && fields.every(field => {
    if (!field.name) return false;
    if (["string", "integer", "number", "float", "boolean"].includes(field.type)) return true;
    if (field.type !== "array" || field.items?.type !== "string") return false;
    const value = values[field.name] ?? field.default;
    return value == null || (Array.isArray(value) && value.every(v => typeof v === "string"));
  });
  const showJSON = json || !simple || !!error;
  const update = (name: string, value: unknown) => {
    const next = { ...values, [name]: value };
    if (value === undefined) delete next[name];
    setRaw(JSON.stringify(next, null, 2));
  };
  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <strong className="text-xs font-medium">{msg("调用参数")}</strong>
        {simple && <Button size="sm" variant="ghost" disabled={!!error} onClick={() => setJson(!json)}>
          {showJSON ? msg("表单模式") : msg("JSON 模式")}
        </Button>}
      </div>
      {showJSON ? <>
        <Textarea aria-label={msg("调用参数 JSON")} spellCheck={false} rows={5} className="font-mono text-xs" value={raw} onChange={e => setRaw(e.target.value)} />
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      </> : fields.map((field, index) => {
        const value = Object.hasOwn(values, field.name) ? values[field.name] : undefined;
        const choices = literalChoices(field);
        const current = value ?? field.default;
        const entries = Array.isArray(current) ? current : [];
        const numeric = ["integer","number","float"].includes(field.type);
        const unsetLabel = field.default != null ? msg("未指定（默认: {0}）", String(field.default)) : msg("未指定");
        return <div key={field.name + index} className="grid min-w-0 w-full gap-1.5 text-xs">
          <div className="flex flex-wrap items-baseline justify-between gap-1.5">
            <span className="break-all font-mono font-medium text-foreground">{field.name}{field.required && <span className="text-destructive"> *</span>}</span>
            <span className="shrink-0 font-mono text-2xs text-muted-foreground">{field.type}</span>
          </div>
          {field.description && <p className="whitespace-normal break-words leading-relaxed text-muted-foreground">{field.description}</p>}
          {choices.length > 0 ?
            <Choice label={msg("调试参数 ") + field.name} value={String(value === undefined ? -1 : choices.findIndex(v => String(v) === String(value)))}
              options={[{ value: "-1", label: unsetLabel }, ...choices.map((v, i) => ({ value: String(i), label: v === "" ? '""' : String(v) }))]}
              onChange={next => update(field.name, choices[Number(next)])} /> :
            field.type === "array" ? <>
              {entries.map((entry, i) => <div key={i} className="flex gap-1">
                <Input aria-label={field.name + " " + (i + 1)} value={entry}
                  onChange={e => update(field.name, entries.map((v, j) => i === j ? e.target.value : v))} />
                <Button size="sm" variant="ghost" onClick={() => update(field.name, entries.filter((_, j) => j !== i))}>{msg("移除")}</Button>
              </div>)}
              <Button size="sm" variant="outline" className="justify-self-start" onClick={() => update(field.name, [...entries, ""])}>{msg("+ 添加值")}</Button>
            </> :
            field.type === "boolean" ?
            <Choice label={field.name} value={value === undefined ? "" : String(value)}
              options={[{ value: "", label: unsetLabel }, { value: "true", label: "true" }, { value: "false", label: "false" }]}
              onChange={next => update(field.name, next === "" ? undefined : next === "true")} /> :
            <Input aria-label={msg("调试参数 ") + field.name} type={field.secure ? "password" : numeric ? "number" : "text"} step={field.type === "integer" ? 1 : "any"}
              placeholder={field.default != null ? msg("默认值") + ": " + JSON.stringify(field.default) : field.name} value={String(value ?? "")}
              onChange={e => update(field.name, e.target.value === "" ? undefined : numeric ? e.target.valueAsNumber : e.target.value)} />}
        </div>;
      })}
    </div>
  );
}
