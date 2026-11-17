// Anonymous cells run code but show nothing: no widgets and no output.
// Play mode hides them.

import type { CellView } from "./protocol.ts";

export function isAnonymous(view: Pick<CellView, "header" | "status" | "widgets" | "log">): boolean {
  if (view.header.kind === "pty" || view.status === "failed") return false;
  return (view.widgets ?? []).length === 0 && view.log.length === 0;
}
