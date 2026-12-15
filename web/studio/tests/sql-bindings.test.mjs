import test from "node:test";
import assert from "node:assert/strict";
import { bindings, layoutSql } from "../src/lib/sql-bindings.ts";

test("sqlite conversion reuses slots and respects existing argument order", () => {
  const q = "SELECT :a, :b, :a, ':a', [name:b] -- :a";
  assert.equal(bindings(q, "sqlite", ["b", "a"]).converted, "SELECT ?2, ?1, ?2, ':a', [name:b] -- :a");
  assert.deepEqual(bindings("SELECT ?2, ?1, ?2, ?", "sqlite").items.map(i => i.index), [1, 2, 3]);
});
test("rejects unsafe or ambiguous automatic binding", () => {
  for (const sql of ["select ?0", "select ?3", "select :a, ?1", "select ?9999999999"])
    assert.ok(bindings(sql, "sqlite").warning);
});
test("ignores quoted literals, escaped quotes, comments and postgres casts", () => {
  const pg = "SELECT $2::text, $1, $2, $$ $3 $$, $tag$ $5 $tag$, 'a''$4' /* /* $6 */ $7 */";
  assert.deepEqual(bindings(pg, "postgres").items.map(b => b.marker), ["$1", "$2"]);
  assert.equal(bindings("SELECT ?, '?', ? /* ? */ # ?", "mysql").items.length, 2);
  assert.equal(bindings("SELECT @name, @name, @@VERSION", "mssql").items.length, 1);
  assert.deepEqual(bindings("SELECT @p2, @p1", "mssql").items.map(b => b.index), [1, 2]);
});
test("layout preserves literals and nested expressions", () => {
  const q = "SELECT 'FROM ?' FROM (SELECT x FROM t) a LEFT JOIN b ON a.x=b.x WHERE x=? ORDER BY x";
  const result = layoutSql(q, "sqlite");
  assert.equal(result, "SELECT 'FROM ?'\nFROM (SELECT x FROM t) a\nLEFT JOIN b ON a.x=b.x\nWHERE x=?\nORDER BY x");
  assert.equal(layoutSql(result, "sqlite"), result);
});
