// Rendered output blocks: the stdout text that follows a `%% output: MODE`
// line, shown as markdown, HTML, JSON or a CSV table.

import DOMPurify from "dompurify";
import { marked } from "marked";
import { Parser } from "./ansi.ts";
import { copyButton, jsonCopyText } from "./copy.ts";
import { parseCSV, prettyJSON, type Mode } from "./modes.ts";

function plainText(text: string): string {
  const parser = new Parser();
  let out = "";
  for (const segment of [...parser.feed(text), ...parser.flush()]) {
    if (segment.kind === "text") out += segment.text;
    else if (segment.kind === "newline") out += "\n";
  }
  return out;
}

// MARKDOWN_RENDERED is the event that a markdown block sends after it renders.
export const MARKDOWN_RENDERED = "sherry:markdown";

export class Block {
  readonly root = document.createElement("div");
  private text = "";
  private scheduled = false;
  private frame: HTMLIFrameElement | null = null;

  constructor(private readonly mode: Exclude<Mode, "text">) {
    this.root.className = `output-block output-${mode}`;
  }

  append(text: string): void {
    this.text += text;
    if (this.scheduled) return;
    this.scheduled = true;
    requestAnimationFrame(() => {
      this.scheduled = false;
      this.render();
    });
  }

  private render(): void {
    switch (this.mode) {
      case "markdown": {
        const html = marked.parse(plainText(this.text), { async: false });
        this.root.innerHTML = DOMPurify.sanitize(html);
        for (const link of this.root.querySelectorAll("a")) {
          link.target = "_blank";
          link.rel = "noopener noreferrer";
        }
        this.root.dispatchEvent(new Event(MARKDOWN_RENDERED, { bubbles: true }));
        return;
      }
      case "html":
        if (!this.frame) {
          this.frame = document.createElement("iframe");
          this.frame.className = "ui-html";
          // No allow-same-origin: the HTML cannot reach the editor or its socket.
          this.frame.setAttribute("sandbox", "allow-scripts allow-forms allow-popups");
          this.root.append(this.frame);
        }
        this.frame.srcdoc = this.text;
        return;
      case "json": {
        const text = plainText(this.text);
        const pretty = prettyJSON(text);
        const pre = document.createElement("pre");
        pre.textContent = pretty ?? text;
        if (pretty === null) pre.className = "output-json-broken";
        this.root.replaceChildren(copyButton(() => jsonCopyText(plainText(this.text))), pre);
        return;
      }
      case "csv":
        this.root.replaceChildren(table(parseCSV(plainText(this.text))));
        return;
    }
  }
}

function table(rows: string[][]): HTMLTableElement {
  const node = document.createElement("table");
  const [head, ...body] = rows;
  if (head) {
    const tr = node.createTHead().insertRow();
    for (const cell of head) tr.append(Object.assign(document.createElement("th"), { textContent: cell }));
  }
  const tbody = node.createTBody();
  for (const row of body) {
    const tr = tbody.insertRow();
    for (const cell of row) tr.insertCell().textContent = cell;
  }
  return node;
}
