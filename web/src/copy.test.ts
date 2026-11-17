import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { jsonCopyText, linesText } from "./copy.ts";

test("jsonCopyText keeps the JSON value", () => {
  fc.assert(
    fc.property(fc.jsonValue(), (value) => {
      const text = JSON.stringify(value);
      assert.deepEqual(JSON.parse(jsonCopyText(text)), JSON.parse(text));
    }),
  );
});

test("jsonCopyText keeps text that does not parse", () => {
  fc.assert(
    fc.property(fc.jsonValue(), fc.string(), (value, tail) => {
      // A line that opens an object twice is never JSON.
      const text = `{{${JSON.stringify(value)}\n${tail}`;
      assert.equal(jsonCopyText(text), text);
    }),
  );
});

test("linesText splits back into the same lines", () => {
  fc.assert(
    fc.property(fc.array(fc.string().filter((s) => !s.includes("\n")), { minLength: 1 }), (lines) => {
      assert.deepEqual(linesText(lines).split("\n"), lines);
    }),
  );
});
