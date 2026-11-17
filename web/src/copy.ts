// Copy-to-clipboard buttons for JSON blocks and plain text output.

import { prettyJSON } from "./modes.ts";

// COPY_LABELS are the button texts before and after a copy.
export const COPY_LABELS = { idle: "Copy", done: "Copied", failed: "Copy failed" } as const;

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
  button.textContent = COPY_LABELS.idle;
  button.title = "Copy to clipboard";
  let timer = 0;
  button.addEventListener("click", (event) => {
    event.stopPropagation();
    const show = (label: string) => {
      button.textContent = label;
      clearTimeout(timer);
      timer = window.setTimeout(() => (button.textContent = COPY_LABELS.idle), COPIED_MS);
    };
    navigator.clipboard.writeText(text()).then(
      () => show(COPY_LABELS.done),
      () => show(COPY_LABELS.failed),
    );
  });
  return button;
}
