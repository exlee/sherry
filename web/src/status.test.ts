import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { playRuns, statusText } from "./status.ts";
import type { Status } from "./protocol.ts";

const statuses: Status[] = ["idle", "queued", "running", "done", "failed", "stale", "cancelled", "hidden", "waiting"];
const name = fc.stringMatching(/^[A-Z_][A-Z0-9_]*$/);
const view = fc.record({
  status: fc.constantFrom(...statuses),
  exit: fc.option(fc.integer(), { nil: undefined }),
  missing: fc.option(fc.array(name), { nil: undefined }),
});

test("a clean exit or no exit shows no text outside waiting and cancelled", () => {
  fc.assert(
    fc.property(view, fc.constantFrom(0, undefined), (v, exit) => {
      if (v.status === "waiting" || v.status === "cancelled") return;
      assert.equal(statusText({ ...v, exit }), "");
    }),
  );
});

test("a non-zero exit shows the exit code unless the cell runs", () => {
  fc.assert(
    fc.property(view, fc.integer().filter((n) => n !== 0), (v, exit) => {
      if (v.status === "running" || v.status === "cancelled" || (v.status === "waiting" && v.missing?.length)) return;
      assert.ok(statusText({ ...v, exit }).includes(String(exit)));
    }),
  );
});

test("a waiting cell names every missing input", () => {
  fc.assert(
    fc.property(view, fc.array(name, { minLength: 1 }), (v, missing) => {
      const text = statusText({ ...v, status: "waiting", missing });
      for (const n of missing) assert.ok(text.includes(n));
    }),
  );
});

test("entering play mode runs exactly the idle and stale cells, in notebook order", () => {
  fc.assert(
    fc.property(fc.array(fc.record({ id: fc.uuid(), status: fc.constantFrom(...statuses) })), (cells) => {
      assert.deepEqual(playRuns(cells, (c) => c.status),cells.filter((c) => c.status === "idle" || c.status === "stale"));
    }),
  );
});
