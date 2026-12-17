import { Trash2 } from "lucide-react";
import { msg } from "@/lib/i18n";
import type { ToolParam } from "@/lib/tool-inputs";
import { Button } from "./ui/button";
import { Input } from "./ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "./ui/select";
import { Textarea } from "./ui/textarea";

const types = ["string", "integer", "float", "boolean"];

// Template inputs are derived from `.name` references in the SQL statement.
// Users only tune metadata here; names cannot be added or removed manually.
export function TemplateInputs({ fields, change }: { fields: ToolParam[]; change: (next: ToolParam[]) => void }) {
  return <div className="space-y-0">
    {fields.map((field, index) => {
      const patch = (changes: Partial<ToolParam>) => change(fields.map((p, i) => i === index ? { ...p, ...changes } : p));
      const allowed = field.allowedValues ?? [];
      const name = field.name;
      const scalar = types.includes(field.type);
      return <details key={field.name} id={"template-" + field.name} data-template-row={field.name} className="sql-parameter template-parameter">
        <summary className="cursor-pointer truncate py-1 font-mono">
          <span className="float-right text-muted-foreground">{field.default != null ? JSON.stringify(field.default) : field.type}</span>
          <code>{name}</code>
          <span className="ml-1.5 font-sans text-2xs text-muted-foreground">{msg("模板变量")}</span>
        </summary>
        <div className="space-y-2 px-1 pb-2 pt-1.5">
          <div className="flex items-center gap-1">
            <code className="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1.5 font-mono text-xs" title={msg("由 SQL 模板中的 .{0} 自动识别", name)}>{name}</code>
            {scalar && <Select value={field.type} onValueChange={type => patch({ type })}>
              <SelectTrigger aria-label={msg("参数类型 ") + name} className="h-7 w-24 text-xs"><SelectValue /></SelectTrigger>
              <SelectContent>{types.map(type => <SelectItem key={type} value={type}>{type}</SelectItem>)}</SelectContent>
            </Select>}
          </div>
          <Textarea aria-label={msg("参数说明 ") + name} placeholder={msg("参数说明")} rows={2} className="text-xs" value={field.description ?? ""} onChange={e => patch({ description: e.target.value })} />
          {scalar && !field.secure && <div className="flex items-center gap-2">
            <label className="flex shrink-0 items-center gap-1.5"><input type="checkbox" checked={field.default != null}
              onChange={e => patch({ default: e.target.checked ? allowed[0] ?? (field.type === "boolean" ? false : field.type === "string" ? "" : 0) : undefined })} />{msg("默认值")}</label>
            {field.default != null && <Input aria-label={msg("默认值") + " " + name} className="h-7 text-xs" value={String(field.default)} onChange={e => patch({ default: e.target.value })} />}
          </div>}
          {scalar && <div className="space-y-1.5">
            <div className="flex items-center justify-between"><span>{msg("允许值")} ({allowed.length})</span>
              <Button variant="ghost" size="sm" onClick={() => patch({ allowedValues: [...allowed, ""] })}>{msg("+ 添加允许值")}</Button>
            </div>
            {allowed.map((v, i) => <div key={i} className="flex items-center gap-1">
              <Input aria-label={msg("允许值") + ` ${name} ${i + 1}`} className="h-7 text-xs" value={String(v)} onChange={e => patch({ allowedValues: allowed.map((x, j) => i === j ? e.target.value : x) })} />
              <Button variant="ghost" size="icon-sm" aria-label={msg("移除") + ` ${name} ${i + 1}`} onClick={() => patch({ allowedValues: allowed.filter((_, j) => j !== i) })}><Trash2 /></Button>
            </div>)}
          </div>}
        </div>
      </details>;
    })}
  </div>;
}
