import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { msg, resolveLocale, setLocale } from "../src/lib/i18n.ts";
import { english } from "../src/lib/messages.ts";
import { englishSchemas } from "../src/lib/schema-labels.ts";

test("saved preference overrides browser detection and unsupported locales fall back to English", () => {
  assert.equal(resolveLocale("en", "zh-CN"), "en");
  assert.equal(resolveLocale("zh-CN", "en-US"), "zh-CN");
  assert.equal(resolveLocale("invalid", "zh-Hans"), "zh-CN");
  assert.equal(resolveLocale(null, "de-DE"), "en");
});

test("translations retain placeholders and do not interpret interpolated names", () => {
  const slots = text => (text.match(/\{\d+\}/g) ?? []).sort();
  for (const [key, value] of Object.entries(english)) {
    assert.ok(value.trim(), key);
    assert.deepEqual(slots(value), slots(key), key);
  }
  setLocale("zh-CN");
  assert.equal(msg("删除 {0}？", "{0}$&"), "删除 {0}$&？");
  setLocale("en");
  assert.equal(msg("删除 {0}？", "{0}$&"), "Delete {0}$&?");
});

test("metadata translations cover Studio labels and preserve data values and the original cache", () => {
  const labels = ["router/schemas_meta.go", "config/prebuilt.go"].flatMap(file => {
    const source = readFileSync(new URL("../../../internal/studio/" + file, import.meta.url), "utf8");
    return Array.from(source.matchAll(/"([^"\n]*[一-龥][^"\n]*)"/g), match => match[1]);
  });
  assert.ok(labels.length > 0);
  const data = { tools: [], sources: [{ label: "SQLite", description: "SQLite", fields: labels.map(title => ({ title, name: "密码", default: "密码" })) }] };
  const translated = englishSchemas(data);
  for (const field of translated.sources[0].fields) {
    assert.doesNotMatch(field.title, /[一-龥]/);
    assert.equal(field.name, "密码");
    assert.equal(field.default, "密码");
  }
  assert.equal(data.sources[0].fields[0].title, labels[0]);
});
