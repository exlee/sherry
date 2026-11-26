// The border color already shows the status. The status text appears only
// when it says more than the color: missing inputs, a non-zero exit code,
// or a cancelled run.

import type { CellView, Status } from "./protocol.ts";
import { t } from "./i18n.ts";

// playRuns picks the cells that a switch to play mode runs: cells that never
// ran and cells with outdated output. Play mode shows only output, so these
// cells would show nothing or stale output.
export function playRuns<T>(cells: readonly T[], status: (cell: T) => Status): T[] {
  return cells.filter((cell) => status(cell) === "idle" || status(cell) === "stale");
}

export function statusText(view: Pick<CellView, "status" | "exit" | "missing">): string {
  const { status, exit, missing } = view;
  if (status === "waiting" && missing?.length) return t("status.waiting", { names: missing.map((name) => `$${name}`).join(" ") });
  if (status === "cancelled") return t("status.cancelled");
  if (status !== "running" && exit !== undefined && exit !== null && exit !== 0) return t("status.exit", { code: exit });
  return "";
}
