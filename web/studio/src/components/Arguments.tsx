import { msg } from "@/lib/i18n";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";

export interface ArgumentField {
  name: string;
  type: string;
  required?: boolean;
  description?: string;
}

export function schemaFields(schema?: Record<string, unknown>): ArgumentField[] {
  if (!schema?.properties || typeof schema.properties !== "object") return [];
  return Object.entries(schema.properties).map(([name, property]) => ({
    name,
    type: typeof property?.type === "string" ? property.type : "json",
    description: typeof property?.description === "string" ? property.description : "",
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
  const simple = fields.length > 0 && fields.every(f => f.name && ["string","integer","number","float","boolean"].includes(f.type));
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
        const numeric = ["integer","number","float"].includes(field.type);
        return <label key={field.name + index} className="grid gap-1.5 text-xs">
          <span className="font-mono">{field.name}{field.required && " *"} · {field.type}</span>
          {field.type === "boolean" ?
            <Choice label={field.name} value={String(value ?? "")}
              options={[{ value: "", label: msg("未指定") }, { value: "true", label: "true" }, { value: "false", label: "false" }]}
              onChange={next => update(field.name, next === "" ? undefined : next === "true")} /> :
            <Input aria-label={msg("调试参数 ") + field.name} type={numeric ? "number" : "text"} step={field.type === "integer" ? 1 : "any"}
              placeholder={field.description || field.name} value={String(value ?? "")}
              onChange={e => update(field.name, e.target.value === "" ? undefined : numeric ? e.target.valueAsNumber : e.target.value)} />}
        </label>;
      })}
    </div>
  );
}
