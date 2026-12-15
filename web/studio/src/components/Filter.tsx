import { msg } from "@/lib/i18n";
import { Search, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

export function matches(query: string, ...fields: string[]) {
  return fields.join(" ").toLowerCase().includes(query.trim().toLowerCase());
}

export function Filter({ value, change, label, empty }: {
  value: string; change: (value: string) => void; label: string; empty: boolean;
}) {
  return (
    <div className="mb-2">
      <div className="relative">
        <Search className="absolute left-2 top-2 size-4 text-muted-foreground" />
        <Input aria-label={label} placeholder={label} value={value} onChange={e => change(e.target.value)}
          className="h-8 px-8 text-xs" />
        {value && <Button type="button" variant="ghost" size="icon" className="absolute right-0 top-0" aria-label={msg("清空搜索")}
          onClick={() => change("")}><X size={14} /></Button>}
      </div>
      {empty && value && <p role="status" className="py-2 text-xs text-muted-foreground">{msg("没有匹配项")}</p>}
    </div>
  );
}
