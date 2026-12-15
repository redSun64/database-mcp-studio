import test from "node:test";
import assert from "node:assert/strict";
import { outputFields } from "../src/lib/output-fields.ts";

test("SQL aliases, mixed types, no inferred database type or row data", () => {
  const preview = outputFields([{ category: "Office", total: 9.5, orders: 2 }, { total: null, orders: "3" }]);
  assert.deepEqual(preview.fields, [
    { name: "category", type: "string" }, { name: "total", type: "number | null" }, { name: "orders", type: "number | string" },
  ]);
  assert.ok(!JSON.stringify(preview).includes("Office"));
});

test("structured rows, nested values, scalar and empty results", () => {
  assert.deepEqual(outputFields({ content: "summary", structuredContent: { rows: [{ items: [], metadata: {}, ok: true }] } }).fields,
    [{ name: "items", type: "array" }, { name: "metadata", type: "object" }, { name: "ok", type: "boolean" }]);
  assert.match(outputFields(["PONG"]).note, /array<string>/);
  assert.match(outputFields(0).note, /number/);
  assert.deepEqual(outputFields([]).fields, []);
  assert.deepEqual(outputFields(null).fields, []);
});

test("sampling is bounded and handles unusual column names", () => {
  const rows = Array(50).fill({ constructor: 1 });
  assert.deepEqual(outputFields([...rows, { later: true }]).fields, [{ name: "constructor", type: "number" }]);
});
