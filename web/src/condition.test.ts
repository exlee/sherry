import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { conditionPassed } from "./condition.ts";
import type { CellView, Kind, Status } from "./protocol.ts";

const kinds: Kind[] = ["cell", "setup", "pty"];
const statuses: Status[] = ["idle", "queued", "running", "done", "failed", "stale", "cancelled", "hidden", "waiting"];

const view = fc.record({
  kind: fc.constantFrom(...kinds),
  cond: fc.option(fc.string(), { nil: undefined }),
  status: fc.constantFrom(...statuses),
  exit: fc.option(fc.integer({ min: 0, max: 255 }), { nil: undefined }),
});

function cell(v: { kind: Kind; cond?: string; status: Status; exit?: number }): Pick<CellView, "header" | "status" | "exit"> {
  return { header: { kind: v.kind, name: "", attrs: {}, cond: v.cond }, status: v.status, exit: v.exit };
}

const conditional = view.filter((v) => !!v.cond && v.kind !== "pty");

test("a cell without a condition always passes", () => {
  fc.assert(
    fc.property(fc.boolean(), view, (before, v) => {
      if (!v.cond) assert.equal(conditionPassed(before, cell(v)), true);
    }),
  );
});

test("a conditional cell that never ran is undecided", () => {
  fc.assert(
    fc.property(conditional, (v) => {
      assert.equal(conditionPassed(false, cell({ ...v, exit: undefined, status: v.status === "hidden" ? "idle" : v.status })), false);
    }),
  );
});

test("a hidden status fails the condition", () => {
  fc.assert(
    fc.property(fc.boolean(), conditional, (before, v) => {
      assert.equal(conditionPassed(before, cell({ ...v, status: "hidden" })), false);
    }),
  );
});

test("an exit code passes the condition", () => {
  fc.assert(
    fc.property(fc.boolean(), conditional, fc.integer({ min: 0, max: 255 }), (before, v, exit) => {
      if (v.status !== "hidden") assert.equal(conditionPassed(before, cell({ ...v, exit })), true);
    }),
  );
});

test("a rerun keeps a passed condition until the result arrives", () => {
  fc.assert(
    fc.property(conditional, (v) => {
      if (v.status !== "hidden") assert.equal(conditionPassed(true, cell({ ...v, exit: undefined })), true);
    }),
  );
});
