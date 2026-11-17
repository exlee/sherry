import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { isAnonymous } from "./anonymous.ts";
import type { CellView, Kind, LogEntry, Status, Widget } from "./protocol.ts";

const kinds: Kind[] = ["cell", "setup", "pty"];
const statuses: Status[] = ["idle", "queued", "running", "done", "failed", "stale", "cancelled", "hidden", "waiting"];
const widget: Widget = { type: "text", name: "X", attrs: {}, line: 0 };
const entry: LogEntry = { stream: "stdout", data: "aGk=" };

const view = fc.record({
  kind: fc.constantFrom(...kinds),
  status: fc.constantFrom(...statuses),
  widgets: fc.option(fc.array(fc.constant(widget), { maxLength: 2 })),
  log: fc.array(fc.constant(entry), { maxLength: 2 }),
});

function cell(v: { kind: Kind; status: Status; widgets: Widget[] | null; log: LogEntry[] }): Pick<CellView, "header" | "status" | "widgets" | "log"> {
  return { header: { kind: v.kind, name: "", attrs: {} }, status: v.status, widgets: v.widgets, log: v.log };
}

test("a cell with output or widgets is never anonymous", () => {
  fc.assert(
    fc.property(view, (v) => {
      if (v.log.length > 0 || (v.widgets ?? []).length > 0) assert.equal(isAnonymous(cell(v)), false);
    }),
  );
});

test("a plain cell without output and widgets is anonymous unless it failed", () => {
  fc.assert(
    fc.property(view, (v) => {
      const bare = { ...v, kind: "cell" as Kind, widgets: null, log: [] };
      assert.equal(isAnonymous(cell(bare)), v.status !== "failed");
    }),
  );
});

test("a terminal cell is never anonymous", () => {
  fc.assert(fc.property(view, (v) => assert.equal(isAnonymous(cell({ ...v, kind: "pty" })), false)));
});
