import { msg } from "./i18n.ts";
// These are schema identifiers, not tool argument values. Quote each database name
// according to its dialect; bound tool parameters remain the runtime's responsibility.
export function quoteIdentifier(name: string, dialect?: string) {
  const quote = dialect?.startsWith("mysql") ? "`" : '"';
  return quote + name.split(quote).join(quote + quote) + quote;
}

export function relationType(type: string) {
  return type === "materialized_view" ? msg("物化视图") : type === "view" ? msg("视图") : msg("表");
}

export function sampleQuery(name: string, dialect?: string) {
  const parts = dialect?.startsWith("postgres") ? name.split(".") : [name];
  return "SELECT * FROM " + parts.map(part => quoteIdentifier(part, dialect)).join(".") + " LIMIT 50;";
}
