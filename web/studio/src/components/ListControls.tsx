import { msg } from "@/lib/i18n";
import { useEffect, useRef, useState } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { TableHead } from "@/components/ui/table";
import { Choice } from "@/components/Choice";

// Keep the current view on editor round trips without writing searches to disk.
const views = new Map<string, View>();
interface View {
  query: string; field: string; status: string; hours: string;
  page: number; size: number; sort: string; descending: boolean; compact: boolean; hidden: string[];
}
const defaults: View = { query: "", field: "", status: "", hours: "", page: 0, size: 20, sort: "time", descending: true, compact: false, hidden: [] };

export function useListView(key: string) {
  const frame = useRef<HTMLDivElement>(null);
  const [view, set] = useState(() => views.get(key) ?? defaults);
  useEffect(() => { views.set(key, view); }, [key, view]);
  useEffect(() => {
    frame.current?.querySelector('[data-slot="table-container"]')?.scrollTo({ top: 0 });
  }, [view.page, view.size, view.sort, view.descending, view.query, view.status, view.hours, view.field]);
  const update = (patch: Partial<View>) => set(old => ({ ...old, page: 0, ...patch }));
  const reset = () => update({ query: "", status: "", field: "", hours: "" });
  const active = !!(view.query || view.status || view.field || view.hours);
  return { view, update, reset, active, frame };
}

type Controls = Pick<ReturnType<typeof useListView>, "view" | "update">;
export function SortHead({ list: { view, update }, column, label }: { list: Controls; column: string; label: string }) {
  const selected = view.sort === column;
  const Icon = !selected ? ArrowUpDown : view.descending ? ArrowDown : ArrowUp;
  return <TableHead aria-sort={selected ? view.descending ? "descending" : "ascending" : undefined}>
    <Button variant="surface" size="fit" className="inline-flex h-9 items-center gap-1 hover:text-foreground" onClick={() => update({
      sort: column, descending: selected ? !view.descending : ["time", "duration"].includes(column),
    })}>{label}<Icon className={selected ? "size-3.5 text-primary" : "size-3.5"} /></Button>
  </TableHead>;
}

export function pageOf<T>(rows: T[], { page, size }: View) {
  const start = Math.min(page, Math.max(0, Math.ceil(rows.length / size) - 1)) * size;
  return rows.slice(start, start + size);
}

export function Pagination({ total, list: { view, update } }: { total: number; list: Controls }) {
  const pages = Math.max(1, Math.ceil(total / view.size));
  const current = Math.min(view.page, pages - 1);
  if (total <= 10) return null;
  return <footer className="list-pages">
    <span role="status" className="mr-auto">{current * view.size + 1}–{Math.min((current + 1) * view.size, total)} {msg("/ 共")} {total} {msg("条")}</span>
    <Choice className="h-8 text-xs" label={msg("每页条数")} value={String(view.size)} onChange={size => update({ size: Number(size) })}
      options={[10, 20, 50, 100].map(n => ({ value: String(n), label: n + msg(" 条 / 页") }))} />
    <Button size="icon" variant="ghost" disabled={!current} aria-label={msg("上一页")} onClick={() => update({ page: current - 1 })}><ChevronLeft /></Button>
    {current + 1} / {pages}
    <Button size="icon" variant="ghost" disabled={current + 1 >= pages} aria-label={msg("下一页")} onClick={() => update({ page: current + 1 })}><ChevronRight /></Button>
  </footer>;
}

export function Facet({ label, values, value, change }: { label: string; values: string[]; value: string; change: (next: string) => void }) {
  const options = [...new Set([...values, value].filter(Boolean))].sort();
  return <Choice className="list-facet" label={label} value={value} onChange={change}
    options={[{ value: "", label: msg("全部{0}", label) }, ...options.map(v => ({ value: v, label: v }))]} />;
}
