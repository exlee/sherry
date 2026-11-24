import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { CODE_SIZE_DELTA, STYLE_KEYS, fontSize, fontStack, formatStyle, TERMINAL_PREFIX, withColors, isStyleLine, parseStyle, withStyle, type DocStyle } from "./docstyle.ts";

const value = fc.string({ maxLength: 20 }).filter((v) => !v.includes("\n"));
const style: fc.Arbitrary<DocStyle> = fc.record(Object.fromEntries(STYLE_KEYS.map((key) => [key, value])) as Record<string, fc.Arbitrary<string>>, {
  requiredKeys: [],
  noNullPrototype: true,
});
// Lines of a preamble that are not style lines.
const other = fc.array(fc.stringMatching(/^[#a-z !/=]{0,20}$/).filter((line) => !isStyleLine(line)), { maxLength: 5 });

test("a formatted style line parses back to the same style", () => {
  fc.assert(fc.property(style, (s) => assert.deepEqual(parseStyle(formatStyle(s)), s)));
});

test("withStyle sets the style and keeps every other line", () => {
  fc.assert(
    fc.property(other, style, style, (lines, first, second) => {
      const once = withStyle(lines.join("\n"), first);
      const twice = withStyle(once, second);
      assert.deepEqual(parseStyle(twice), second);
      assert.deepEqual(
        twice.split("\n").filter((line) => !isStyleLine(line)),
        once.split("\n").filter((line) => !isStyleLine(line)),
      );
      assert.equal(twice.split("\n").filter(isStyleLine).length, 1);
    }),
  );
});

test("a new style line goes after the shebang", () => {
  fc.assert(
    fc.property(other, style, (lines, s) => {
      const out = withStyle(["#!/usr/bin/env bash", ...lines].join("\n"), s).split("\n");
      assert.ok(out[0]?.startsWith("#!"));
      assert.ok(isStyleLine(out[1] ?? ""));
    }),
  );
});

test("no style line gives an empty style", () => {
  fc.assert(fc.property(other, (lines) => assert.deepEqual(parseStyle(lines.join("\n")), {})));
});

test("font stack quotes names, keeps generic families and ends with the fallback", () => {
  const name = fc.stringMatching(/^[A-Za-z][A-Za-z ]{0,15}[A-Za-z]$/);
  fc.assert(
    fc.property(fc.array(name, { minLength: 1, maxLength: 3 }), name, (names, fallback) => {
      const stack = fontStack(names.join(", "), fallback);
      assert.ok(stack.endsWith(fallback));
      for (const n of names) assert.ok(stack.includes(`"${n}"`));
    }),
  );
  assert.ok(fontStack("monospace", "x").startsWith("monospace,"));
});

test("font size accepts numbers above the code size delta only", () => {
  fc.assert(fc.property(fc.integer({ min: CODE_SIZE_DELTA + 1, max: 100 }), (n) => assert.equal(fontSize(String(n)), n)));
  fc.assert(fc.property(fc.integer({ min: 0, max: 100 }), (n) => assert.equal(fontSize(`${n}px`), n > CODE_SIZE_DELTA ? n : undefined)));
  for (const bad of [undefined, "", "big", "-3", "1e3"]) assert.equal(fontSize(bad), undefined);
});

const hex = fc.stringMatching(/^#[0-9a-f]{6}$/);
const names = fc.uniqueArray(fc.stringMatching(/^[a-z][a-zA-Z]{0,8}$/), { minLength: 1, maxLength: 6 });
const palette = names.chain((keys) => fc.tuple(fc.constant(keys), fc.array(hex, { minLength: keys.length, maxLength: keys.length })));
const theme = fc.tuple(palette, palette).map(([[uk, uv], [tk, tv]]) => ({
  name: "t",
  ui: Object.fromEntries(uk.map((k, i) => [k, uv[i] as string])),
  terminal: Object.fromEntries(tk.map((k, i) => [k, tv[i] as string])),
}));

test("colors override known names of both groups and nothing else", () => {
  fc.assert(
    fc.property(theme, hex, hex, (t, a, b) => {
      const ui = Object.keys(t.ui)[0] as string;
      const term = Object.keys(t.terminal)[0] as string;
      const before = structuredClone(t);
      const out = withColors(t, `${ui}=${a}, ${TERMINAL_PREFIX}${term}=${b} zz9=${a} constructor=${a} ${TERMINAL_PREFIX}toString=${b} ${ui}=nope`);
      assert.deepEqual(t, before);
      assert.deepEqual(out.ui, { ...t.ui, [ui]: a });
      assert.deepEqual(out.terminal, { ...t.terminal, [term]: b });
    }),
  );
});

test("no colors value keeps the theme", () => {
  fc.assert(fc.property(theme, (t) => assert.deepEqual(withColors(t, undefined), t)));
});
