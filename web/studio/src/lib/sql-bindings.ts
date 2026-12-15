import { msg } from "./i18n.ts";
// Retain offsets for Monaco; only transform tokens outside literals and comments.
interface Token { text: string; start: number; depth: number }
function tokens(sql: string, db: string) {
  const out: Token[] = [];
  const pg = db === "postgres";
  const mysql = db === "mysql";
  const re = /\s+|--|\/\*|\$\$|\$[a-z_]\w*\$|\$\d+|\?\d*|::|@@?\w+|:[a-z_]\w*|[a-z_][\w$]*|./giy;
  let depth = 0;
  while (re.lastIndex < sql.length) {
    const start = re.lastIndex;
    const text = re.exec(sql)![0];
    if (/^\s/.test(text)) continue;
    if ((text === "--" && (!mysql || /\s/.test(sql[re.lastIndex] ?? " "))) || (mysql && text === "#")) {
      const end = sql.indexOf("\n", re.lastIndex);
      re.lastIndex = end < 0 ? sql.length : end;
      continue;
    }
    if (text === "/*") {
      let level = 1;
      while (re.lastIndex < sql.length && level) {
        const pair = sql.slice(re.lastIndex, re.lastIndex + 2);
        if (pair === "*/") { level--; re.lastIndex += 2; }
        else if ((pg || db === "mssql") && pair === "/*") { level++; re.lastIndex += 2; }
        else re.lastIndex++;
      }
      continue;
    }
    if (pg && text.startsWith("$") && text.endsWith("$")) {
      const end = sql.indexOf(text, re.lastIndex);
      re.lastIndex = end < 0 ? sql.length : end + text.length;
      continue;
    }
    if (["'", '"', "\x60"].includes(text) || (text === "[" && !pg && !mysql)) {
      const close = text === "[" ? "]" : text;
      const escape = mysql || (pg && /[eE]/.test(sql[start - 1] ?? ""));
      while (re.lastIndex < sql.length) {
        const ch = sql[re.lastIndex++];
        if (ch === "\\" && escape) re.lastIndex++;
        if (ch !== close) continue;
        if (sql[re.lastIndex] !== close) break;
        re.lastIndex++;
      }
      continue;
    }
    if (text === "(") depth++;
    out.push({ text, start, depth });
    if (text === ")") depth--;
  }
  return out;
}

// Opt-in whitespace-only layout. Preserve comments, literal text and nested queries.
export function layoutSql(sql: string, db: string) {
  const clauses = /^(FROM|WHERE|HAVING|LIMIT|OFFSET|RETURNING|UNION|LEFT|RIGHT|INNER|FULL|CROSS|JOIN|GROUP|ORDER|SET|VALUES)$/i;
  const parts = tokens(sql, db);
  const output: string[] = [];
  let last = 0;
  parts.forEach(({ text, start, depth }, i) => {
    if (depth || !i || !clauses.test(text)) return;
    if (/^JOIN$/i.test(text) && /^(LEFT|RIGHT|INNER|FULL|CROSS|OUTER)$/i.test(parts[i - 1].text)) return;
    if (/^(GROUP|ORDER)$/i.test(text) && !/^BY$/i.test(parts[i + 1]?.text ?? "")) return;
    let at = start;
    while (at && /[ \t]/.test(sql[at - 1])) at--;
    if (at === start || !at || /[\r\n]/.test(sql[at - 1])) return;
    output.push(sql.slice(last, at), "\n");
    last = start;
  });
  return output.join("") + sql.slice(last);
}

export interface Binding { index: number; marker: string; name: string; start: number; named: boolean }
export function bindings(sql: string, db: string, order: string[] = []) {
  const slots = new Map<number, Binding>();
  const names = new Map<string, number>();
  const replacements: { start: number; marker: string; index: number }[] = [];
  let max = 0;
  let positional = false;
  let warning = "";
  for (const { text, start } of tokens(sql, db)) {
    let index: number;
    let name = "";
    if (db === "mysql" && text === "?") index = max + 1;
    else if (db === "postgres" && /^\$\d+$/.test(text)) index = Number(text.slice(1));
    else if (db === "sqlite" && /^\?\d*$/.test(text)) index = text === "?" ? max + 1 : Number(text.slice(1));
    else if (db === "mssql" && /^@p\d+$/i.test(text)) index = Number(text.slice(2));
    else if ((db === "sqlite" && /^:[a-z_]\w*$/i.test(text)) || (db === "mssql" && /^@[a-z]\w*$/i.test(text))) {
      name = text.slice(1);
      index = names.get(name) ?? max + 1;
      names.set(name, index);
      if (db === "sqlite") replacements.push({ start, marker: text, index: order.indexOf(name) + 1 || index });
    } else continue;
    if (!name) positional = true;
    if (!Number.isSafeInteger(index) || index < 1 || index > 256 || /^[?$]0/.test(text)) {
      warning = msg("自动联动仅支持 1–256 的连续编号，请手动核对。");
      break;
    }
    max = Math.max(max, index);
    if (!slots.has(index)) slots.set(index, { index, marker: text, start, name: name || "param" + index, named: !!name });
  }
  const items = [...slots.values()].sort((a, b) => a.index - b.index);
  if (!warning && slots.size !== max) warning = msg("占位符编号不连续，请从 1 开始检查。");
  if (names.size && positional) warning = msg("命名与位置参数混用，请统一后同步。");
  const segments: string[] = [];
  let last = 0;
  for (const r of replacements) {
    segments.push(sql.slice(last, r.start), "?" + r.index);
    last = r.start + r.marker.length;
  }
  return { items, warning, converted: warning || !last ? sql : segments.join("") + sql.slice(last) };
}
