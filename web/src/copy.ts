// Copy-to-clipboard buttons for JSON blocks and plain text output.

import { prettyJSON } from "./modes.ts";
import { t } from "./i18n.ts";

// COPIED_MS is how long the button shows the result of a copy.
const COPIED_MS = 1200;

// jsonCopyText is the text that the copy button of a JSON block copies:
// the pretty JSON, or the text as it came while the text does not parse.
export function jsonCopyText(text: string): string {
  return prettyJSON(text) ?? text;
}

// linesText joins the text of output lines into one string.
export function linesText(lines: Iterable<string>): string {
  return [...lines].join("\n");
}

// copyButton makes a button that puts the result of text() on the clipboard.
export function copyButton(text: () => string): HTMLButtonElement {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "copy-button";
  button.textContent = t("copy.idle");
  button.title = t("copy.title");
  let timer = 0;
  button.addEventListener("click", (event) => {
    event.stopPropagation();
    const show = (label: string) => {
      button.textContent = label;
      clearTimeout(timer);
      timer = window.setTimeout(() => (button.textContent = t("copy.idle")), COPIED_MS);
    };
    navigator.clipboard.writeText(text()).then(
      () => show(t("copy.done")),
      () => show(t("copy.failed")),
    );
  });
  return button;
}
