import { english } from "./messages.ts";

export type Locale = "zh-CN" | "en";
const preference = "studio_language";

export function resolveLocale(saved: string | null, browser: string): Locale {
  if (saved === "zh-CN" || saved === "en") return saved;
  return /^zh(?:-|$)/i.test(browser) ? "zh-CN" : "en";
}

function initialLocale() {
  let saved = null;
  try { saved = globalThis.localStorage?.getItem(preference); } catch { /* Storage may be disabled. */ }
  return resolveLocale(saved, globalThis.navigator?.language ?? "en");
}

export let locale = initialLocale();
if (typeof document !== "undefined") document.documentElement.lang = locale;

export function setLocale(next: Locale) {
  locale = next;
  if (typeof document !== "undefined") document.documentElement.lang = next;
  try { globalThis.localStorage?.setItem(preference, next); } catch { /* Use the in-memory choice. */ }
}

// Only interpolate values once. User input is never used as a translation key.
export function msg(key: keyof typeof english, ...args: (string | number)[]): string {
  const pattern = locale === "en" ? english[key] : key;
  return args.length ? pattern.replace(/\{(\d+)\}/g, (token, i) => String(args[Number(i)] ?? token)) : pattern;
}
