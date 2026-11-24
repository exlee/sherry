import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { formatStyle } from "./docstyle.ts";
import { activeIndex, fileTitle, outlineEntries } from "./outline.ts";

const word = fc.stringMatching(/^[A-Za-z0-9][A-Za-z0-9 ]{0,20}[A-Za-z0-9]$|^[A-Za-z0-9]$/);
const heading = fc.record({ level: fc.integer({ min: 1, max: 6 }), text: word });

test("title is the first comment line after the shebang", () => {
  fc.assert(
    fc.property(word, fc.array(word), (title, rest) => {
      const preamble = ["#!/usr/bin/env bash", `# ${title}`, ...rest.map((line) => `# ${line}`)].join("\n");
      assert.equal(fileTitle(preamble), title);
    }),
  );
});

test("the style line is not the title", () => {
  fc.assert(
    fc.property(word, (title) => {
      const preamble = ["#!/usr/bin/env bash", formatStyle({ theme: title }), `# ${title}`].join("\n");
      assert.equal(fileTitle(preamble), title);
    }),
  );
});

test("no title when the preamble has no comment text", () => {
  fc.assert(
    fc.property(fc.constantFrom("", "#!/bin/bash", "#!/bin/bash\n#\n\n", "echo hi"), (preamble) => {
      assert.equal(fileTitle(preamble), undefined);
    }),
  );
});

test("entries: without a title, only the headings", () => {
  fc.assert(
    fc.property(fc.array(heading), (headings) => {
      const entries = outlineEntries(undefined, headings);
      assert.deepEqual(
        entries.map((e) => e.text),
        headings.map((h) => h.text),
      );
    }),
  );
});

test("entries: title first, then headings in order, smallest level at depth 0", () => {
  fc.assert(
    fc.property(word, fc.array(heading), (title, headings) => {
      const entries = outlineEntries(title, headings);
      assert.equal(entries.length, headings.length + 1);
      assert.deepEqual(entries[0], { depth: 0, text: title });
      const rest = entries.slice(1);
      rest.forEach((entry, i) => {
        assert.equal(entry.text, headings[i]!.text);
        assert.ok(entry.depth >= 0);
      });
      if (rest.length) assert.equal(Math.min(...rest.map((e) => e.depth)), 0);
      for (let i = 0; i < headings.length; i++) {
        for (let j = 0; j < headings.length; j++) {
          assert.equal(Math.sign(rest[i]!.depth - rest[j]!.depth), Math.sign(headings[i]!.level - headings[j]!.level));
        }
      }
    }),
  );
});

test("active entry is the last one at or above the offset", () => {
  const tops = fc.array(fc.integer({ min: -1000, max: 1000 }), { minLength: 1 }).map((list) => list.sort((a, b) => a - b));
  fc.assert(
    fc.property(tops, fc.integer({ min: -1200, max: 1200 }), (list, offset) => {
      const index = activeIndex(list, offset);
      assert.ok(index >= 0 && index < list.length);
      for (let i = index + 1; i < list.length; i++) assert.ok(list[i]! > offset);
      if (index > 0) assert.ok(list[index]! <= offset);
    }),
  );
});
