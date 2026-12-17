import test from "node:test";
import assert from "node:assert/strict";
import { debugFields, literalChoices, mergeTemplateFields, querySQL, templateConfig, templateFields } from "../src/lib/tool-inputs.ts";

const templates = [
  { name: "dimension", type: "string", default: "day", allowedValues: ["day", "status"] },
  { name: "metric", type: "string", default: "count" },
  { name: "chart_type", type: "string", default: "auto" },
  { name: "title", type: "string", default: "" },
];
const bindings = Array.from({ length: 7 }, (_, i) => ({ name: `filter_${i}`, type: "string" }));

test("debug includes both groups without moving SQL bindings", () => {
  const inputs = debugFields(templates, bindings);
  assert.equal(inputs.length, 11);
  assert.equal(inputs[3].required, false);
  assert.equal(inputs[4].required, true);
  assert.equal(bindings[0].name, "filter_0");
  assert.deepEqual(templateConfig(templates, bindings), templates);
  assert.throws(() => templateConfig(templates, [{ name: "metric" }]));
  assert.throws(() => templateConfig([{ ...templates[0], default: "other" }], []));
});

test("preserve typed defaults, regex constraints and derived arguments", () => {
  const [n, b] = templateConfig([
    { name: "limit", type: "integer", default: "0", allowedValues: ["0", "2"] },
    { name: "enabled", type: "boolean", default: "false" },
  ], []);
  assert.deepEqual(n.allowedValues, [0, 2]);
  assert.equal(n.default, 0);
  assert.equal(b.default, false);
  assert.throws(() => templateConfig([{ ...n, default: "2.2" }], []));
  assert.deepEqual(literalChoices(templates[0]), ["day", "status"]);
  assert.deepEqual(literalChoices({ allowedValues: ["^T[0-9]+$"] }), []);
  assert.equal(debugFields([{ name: "hidden", valueFromParam: "metric" }]).length, 0);
});

test("extracts Go template inputs from SQL in source order", () => {
  const sql = `
SELECT 1
{{- if eq .dimension "ticket_type"}}
  {{ .title }}
{{ else if eq .dimension "status" }}
  {{ array .status_values }} {{ .dimension.extra }}
{{ end }}`;
  assert.deepEqual(templateFields(sql), ["dimension", "title", "status_values"]);
  const merged = mergeTemplateFields(sql, [{ name: "title", type: "string", default: "A" }]);
  assert.deepEqual(merged.map(f => f.name), ["dimension", "title", "status_values"]);
  assert.equal(merged[1].default, "A");
  const withExtra = mergeTemplateFields(sql, [
    { name: "title", type: "string", default: "A" },
    { name: "chart_type", type: "string", default: "auto" },
  ]);
  assert.deepEqual(withExtra.map(f => f.name), ["dimension", "title", "status_values", "chart_type"]);
  assert.deepEqual(templateFields("SELECT ? AS ok"), []);
});

test("SQL preview reads only returned structured query metadata", () => {
  assert.equal(querySQL({ sql: "not metadata" }), "");
  assert.equal(querySQL({ structuredContent: { query: { sql: "SELECT 1" } } }), "SELECT 1");
});
