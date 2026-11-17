// A cell with a marker condition shows in play mode only after the
// condition passed. The kernel reports a failed condition as "hidden" only
// at the end of a run, so before that the condition is undecided.

import type { CellView } from "./protocol.ts";

type View = Pick<CellView, "header" | "status" | "exit">;

// conditionPassed returns whether the condition of view passed, given
// whether it passed before. A cell without a condition always passes. PTY
// cells never run on their own; the kernel probes their condition and
// reports only a failure.
export function conditionPassed(before: boolean, view: View): boolean {
  if (!view.header.cond || view.header.kind === "pty") return true;
  if (view.status === "hidden") return false;
  if (view.exit !== undefined && view.exit !== null) return true;
  return before;
}
