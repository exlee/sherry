import type { BashInfo } from "./protocol.ts";

// CELL_REF is how a cell reads the stdout of an earlier cell.
export const CELL_REF = "${CELL[name]}";

// bashWarning returns the tooltip for a bash without associative arrays, or
// "" when the bash has them.
export function bashWarning(bash: BashInfo | undefined): string {
  if (bash?.assoc) return "";
  const which = bash?.version ? `bash ${bash.version} has` : "The bash version is unknown, so bash may have";
  return `${which} no associative arrays. Cells get no ${CELL_REF}. Start sherry with --bash set to bash 4 or later.`;
}
