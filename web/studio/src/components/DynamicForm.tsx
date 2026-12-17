import { msg } from "@/lib/i18n";
import { useState } from "react";
import type { FieldSchema } from "@toolbox-studio/shared";
import { Choice } from "@/components/Choice";
import { Disclosure } from "@/components/Disclosure";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

type Config = Record<string, unknown>;
const poolFields = new Set(["maxOpenConns", "maxIdleConns", "maxLifetimeSeconds", "maxIdleSeconds"]);
const structured = (field: FieldSchema) => field.type === "array" || field.type === "json";

// Keep incomplete JSON in the draft so invalid edits can never submit an older value.
export function formConfig(fields: FieldSchema[], value: Config): Config {
  const config = { ...value };
  for (const field of fields) {
    const v = config[field.name];
    if (field.required && (v == null || v === "" || (field.name === "database" && !String(v).trim()))) throw new Error(msg("请填写") + field.title);
    if (field.type === "integer" && v != null && !Number.isSafeInteger(v)) throw new Error(field.title + msg(" 需要整数"));
    if (poolFields.has(field.name) && typeof v === "number") {
      const min = field.name === "maxIdleConns" ? 0 : 1;
      if (v < min || v > 2147483647) throw new Error(field.title + msg("应在 ") + min + msg(" 至 2147483647 之间"));
      if (field.name === "maxIdleConns" && typeof value.maxOpenConns === "number" && v > value.maxOpenConns)
        throw new Error(msg("最大空闲连接数不能超过最大连接数"));
    }
    if (v == null || !structured(field)) continue;
    let parsed = v;
    if (typeof v === "string") {
      try { parsed = JSON.parse(v); } catch { throw new Error(field.title + msg(" 的 JSON 格式有误")); }
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) !== (field.type === "array")) {
      throw new Error(field.title + (field.type === "array" ? msg(" 需要 JSON 数组") : msg(" 需要 JSON 对象")));
    }
    config[field.name] = parsed;
  }
  return config;
}

export function DynamicForm({ fields, value, onChange, validate, invalid, connectionLayout, flattenOptional }: {
  connectionLayout?: boolean;
  flattenOptional?: boolean;
  invalid?: number;
  validate?: boolean;
  fields: FieldSchema[]; value: Config; onChange: (next: Config) => void;
}) {
  const [touched, setTouched] = useState<Set<string>>(new Set());
  const main = fields.filter(f => f.required || ["username", "user", "password", "database", "host", "port", "baseUrl", "collection", "serviceName", "method", "address", "requestBody"].includes(f.name));
  const pool = fields.filter(f => poolFields.has(f.name) && !main.includes(f));
  const optional = fields.filter(f => !main.includes(f) && !pool.includes(f));
  function render(f: FieldSchema) {
    const id = "field-" + f.name;
    const raw = value[f.name] ?? f.default;
    const str = typeof raw === "object" ? JSON.stringify(raw, null, 2) : String(raw ?? "");
    const update = (v: unknown) => onChange({ ...value, [f.name]: v === "" ? undefined : v });
    const title = <Label htmlFor={id} className="text-xs font-medium">{f.title}{f.required && <span className="text-destructive">*</span>}</Label>;
    let error = "";
    if (validate || touched.has(f.name)) {
      try { formConfig([f], value); } catch (e) { error = (e as Error).message; }
    }
    const validation = { "aria-required": f.required, "aria-invalid": !!error, "aria-describedby": error ? id + "-error" : undefined };
    return <div key={id} className="min-w-0 space-y-1.5" onBlur={() => setTouched(old => new Set(old).add(f.name))}>
      {title}
      {f.enum || f.type === "boolean" ? <Choice id={id} label={f.title} value={str}
        options={[
          ...(!f.required ? [{ value: "", label: msg("使用默认值") }] : []),
          ...(f.enum?.map(v => ({ value: v, label: v })) ?? [{ value: "true", label: msg("开启") }, { value: "false", label: msg("关闭") }]),
        ]}
        onChange={v => update(f.type === "boolean" && v ? v === "true" : v)} /> : structured(f) || f.type === "text" ? <Textarea {...validation} id={id} rows={3} spellCheck={false} className="font-mono text-xs" value={str}
        placeholder={f.placeholder ?? (f.type === "array" ? msg("JSON 数组 []") : f.type === "json" ? msg("JSON 对象 {}") : "")} onChange={e => update(e.target.value)} /> :
        <Input {...validation} id={id} type={f.secret ? "password" : f.type === "integer" ? "number" : "text"} autoComplete={f.secret ? "new-password" : "off"}
          value={str} placeholder={f.placeholder} onChange={e => update(f.type === "integer" && e.target.value ? e.target.valueAsNumber : e.target.value)} />}
      {error && <p id={id + "-error"} role="alert" className="text-xs text-destructive">{error}</p>}
    </div>;
  }
  const rows = [];
  for (let i = 0; i < main.length; i++) {
    const field = main[i];
    const next = main[i + 1];
    const host = field.name === "host" && next?.name === "port";
    const credentials = ["user", "username"].includes(field.name) && next?.name === "password";
    if (connectionLayout && (host || credentials)) {
      rows.push(<div key={field.name} className={host ? "connection-pair connection-host" : "connection-pair"}>
        {render(field)}{render(next)}
      </div>);
      i++;
    } else {
      rows.push(render(field));
    }
  }
  return <div className="space-y-3.5">{rows}
    {!!pool.length && <Disclosure key={"pool-" + invalid} title={msg("连接池")} defaultOpen={pool.some(f => value[f.name] !== undefined)}>
      <p className="py-2 text-xs text-muted-foreground">{msg("留空使用驱动默认值。限制按数据源和运行实例分别生效。")}</p>
      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">{pool.map(render)}</div>
    </Disclosure>}
    {!!optional.length && (flattenOptional
      ? <div className="space-y-3.5">{optional.map(render)}</div>
      : <Disclosure key={invalid} title={msg("更多配置 · ") + optional.length} defaultOpen={optional.some(f => value[f.name] !== undefined)}>
        <div className="space-y-3.5 pt-3">{optional.map(render)}</div>
      </Disclosure>)}
  </div>;
}
