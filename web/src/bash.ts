import type { BashInfo } from "./protocol.ts";
import { t } from "./i18n.ts";

// CELL_REF is how a cell reads the stdout of an earlier cell.
export const CELL_REF = "${CELL[name]}";

// bashWarning returns the tooltip for a bash without associative arrays, or
// "" when the bash has them.
export function bashWarning(bash: BashInfo | undefined): string {
  if (bash?.assoc) return "";
  return bash?.version ? t("bash.noAssoc", { version: bash.version, ref: CELL_REF }) : t("bash.unknown", { ref: CELL_REF });
}
