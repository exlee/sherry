import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { CELL_REF, bashWarning } from "./bash.ts";

test("bashWarning is empty for every bash with associative arrays", () => {
  fc.assert(fc.property(fc.string(), (version) => bashWarning({ version, assoc: true }) === ""));
});

test("bashWarning names the version and the CELL reference without associative arrays", () => {
  fc.assert(
    fc.property(fc.string({ minLength: 1 }), (version) => {
      const warning = bashWarning({ version, assoc: false });
      return warning.includes(version) && warning.includes(CELL_REF);
    }),
  );
});

test("bashWarning warns when the version is unknown", () => {
  assert.ok(bashWarning(undefined).includes(CELL_REF));
  assert.ok(bashWarning({ version: "", assoc: false }).includes(CELL_REF));
});
