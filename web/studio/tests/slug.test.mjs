import assert from "node:assert/strict";
import test from "node:test";
import { isValidSlug } from "../src/lib/slug.ts";

test("slug validation matches the backend contract", () => {
  for (const value of ["a", "acme", "acme-1", "acme_1", "0", "a".repeat(63)]) {
    assert.equal(isValidSlug(value), true, value);
  }
  for (const value of ["", "企业工作空间", "Acme", "-acme", "acme-", "_acme", "a".repeat(64)]) {
    assert.equal(isValidSlug(value), false, value);
  }
});
