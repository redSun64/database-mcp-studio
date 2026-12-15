import { msg } from "@/lib/i18n";
import { useMemo, useState } from "react";
import { copyText } from "@/lib/workspace";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

function extract(value: unknown) {
  if (!value || typeof value !== "object" || !("content" in value || "structuredContent" in value)) return value;
  const result = value as { structuredContent?: unknown; content?: unknown };
  if (result.structuredContent != null) return result.structuredContent;
  const parts = result.content;
  if (!Array.isArray(parts) || !parts.every(p => p?.type === "text")) return parts;
  const decoded = parts.map(p => {
    try { return JSON.parse(p.text); } catch { return p.text; }
  });
  return decoded.length === 1 && Array.isArray(decoded[0]) ? decoded[0] : decoded;
}

export function ToolResult({ result }: { result: unknown }) {
  const [requested, setPage] = useState(0);
  const data = useMemo(() => extract(result), [result]);
  const rows = data && typeof data === "object" && "rows" in data ? data.rows : data;
  const size = 50;
  if (!Array.isArray(rows) || !rows.length || !rows.every(row => row && typeof row === "object" && !Array.isArray(row))) {
    return <pre className="response">{JSON.stringify(data, null, 2)}</pre>;
  }
  const page = Math.min(requested, Math.ceil(rows.length / size) - 1);
  function download() {
    const url = URL.createObjectURL(new Blob([JSON.stringify(rows, null, 2)], { type: "application/json" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "tool-result.json";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  const columns = [...new Set(rows.flatMap(row => Object.keys(row)))];
  return <div className="space-y-3">
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span className="mr-auto">{rows.length} {msg("行 ·")} {columns.length} {msg("列")}</span>
      <Button variant="ghost" size="sm" onClick={() => copyText(JSON.stringify(rows, null, 2))}>{msg("复制表格")}</Button>
      <Button variant="ghost" size="sm" onClick={download}>{msg("导出 JSON")}</Button>
      {rows.length > size && <>
        <Button variant="outline" size="sm" disabled={!page} onClick={() => setPage(page - 1)}>{msg("上一页")}</Button>
        {page + 1} / {Math.ceil(rows.length / size)}
        <Button variant="outline" size="sm" disabled={(page + 1) * size >= rows.length} onClick={() => setPage(page + 1)}>{msg("下一页")}</Button>
      </>}
    </div>
    <Table>
      <TableHeader><TableRow>{columns.map(c => <TableHead key={c}>{c}</TableHead>)}</TableRow></TableHeader>
      <TableBody>
        {rows.slice(page * size, (page + 1) * size).map((row, i) => (
          <TableRow key={i}>{columns.map(c => {
            const value = Object.hasOwn(row, c) ? row[c] : undefined;
            return <TableCell key={c} className="max-w-80 whitespace-pre-wrap break-all font-mono text-xs">
              {typeof value === "string" ? value : JSON.stringify(value) ?? "—"}
            </TableCell>;
          })}</TableRow>
        ))}
      </TableBody>
    </Table>
  </div>;
}
