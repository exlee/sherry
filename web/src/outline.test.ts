import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { activeIndex, outlineEntries, type OutlineSource } from "./outline.ts";
import type { Kind, Status } from "./protocol.ts";

const kinds: Kind[] = ["cell", "setup", "pty"];
const statuses: Status[] = ["idle", "queued", "running", "done", "failed", "stale", "cancelled"];

const source: fc.Arbitrary<OutlineSource> = fc.record({
  id: fc.string(),
  header: fc.record({ kind: fc.constantFrom(...kinds), name: fc.string(), attrs: fc.constant({}) }),
  status: fc.constantFrom(...statuses),
});

test("outline has one entry per cell, in order, with id, kind and status", () => {
  fc.assert(
    fc.property(fc.array(source), (views) => {
      const entries = outlineEntries(views);
      assert.equal(entries.length, views.length);
      entries.forEach((entry, i) => {
        assert.equal(entry.id, views[i]!.id);
        assert.equal(entry.kind, views[i]!.header.kind);
        assert.equal(entry.status, views[i]!.status);
      });
    }),
  );
});

test("named cells use the name; unnamed cells get distinct non-empty labels", () => {
  fc.assert(
    fc.property(fc.array(source), (views) => {
      const entries = outlineEntries(views);
      const unnamed: string[] = [];
      entries.forEach((entry, i) => {
        const name = views[i]!.header.name.trim();
        assert.ok(entry.label.length > 0);
        if (name) assert.equal(entry.label, name);
        else unnamed.push(entry.label);
      });
      assert.equal(new Set(unnamed).size, unnamed.length);
    }),
  );
});

test("active cell is the first one that reaches below the offset", () => {
  const bottoms = fc.array(fc.integer({ min: -1000, max: 1000 })).map((list) => list.sort((a, b) => a - b).map((bottom) => ({ bottom })));
  fc.assert(
    fc.property(bottoms, fc.integer({ min: -1200, max: 1200 }), (boxes, offset) => {
      const index = activeIndex(boxes, offset);
      if (boxes.length === 0) return assert.equal(index, -1);
      assert.ok(index >= 0 && index < boxes.length);
      for (let i = 0; i < index; i++) assert.ok(boxes[i]!.bottom <= offset);
      if (boxes[index]!.bottom <= offset) assert.equal(index, boxes.length - 1);
    }),
  );
});
