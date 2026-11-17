import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { allTags, formatHash, parseHash, shown } from "./tags.ts";

const tag = fc.stringMatching(/^[^,\s]{1,8}$/);
const tags = fc.uniqueArray(tag, { maxLength: 5 });

test("hash round trip keeps the selection and other keys", () => {
  fc.assert(
    fc.property(tags, fc.constantFrom("", "#a=1", "#x=y&z=2"), (selected, hash) => {
      const out = formatHash(hash, new Set(selected));
      assert.deepEqual([...parseHash(out)].sort(), [...selected].sort());
      const other = [...new URLSearchParams(hash.slice(1))];
      for (const [key, value] of other) assert.equal(new URLSearchParams(out.slice(1)).get(key), value);
    }),
  );
});

test("a cell shows when nothing is selected, it has no tags, or a tag matches", () => {
  fc.assert(
    fc.property(tags, tags, (cellTags, selected) => {
      const expect = selected.length === 0 || cellTags.length === 0 || cellTags.some((t) => selected.includes(t));
      assert.equal(shown(cellTags, new Set(selected)), expect);
    }),
  );
});

test("allTags lists each tag once in first-use order", () => {
  fc.assert(
    fc.property(fc.array(tags), (cells) => {
      const list = allTags(cells);
      assert.equal(new Set(list).size, list.length);
      assert.deepEqual(new Set(list), new Set(cells.flat()));
      const first = (t: string) => cells.flat().indexOf(t);
      for (let i = 1; i < list.length; i++) assert.ok(first(list[i - 1]!) < first(list[i]!));
    }),
  );
});
