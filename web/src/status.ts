// The border color already shows the status. The status text appears only
// when it says more than the color: missing inputs, a non-zero exit code,
// or a cancelled run.

import type { CellView } from "./protocol.ts";

export function statusText(view: Pick<CellView, "status" | "exit" | "missing">): string {
  const { status, exit, missing } = view;
  if (status === "waiting" && missing?.length) return `waiting for ${missing.map((name) => `$${name}`).join(" ")}`;
  if (status === "cancelled") return status;
  if (status !== "running" && exit !== undefined && exit !== null && exit !== 0) return `exit ${exit}`;
  return "";
}
