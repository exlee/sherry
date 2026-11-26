// Notebook outline, as in marimo: the file title, then the headings of the
// rendered markdown output, indented by level. A click scrolls to the
// heading; the entry of the heading at the top of the view is active. The
// pure helpers carry the logic; Outline only renders.

import { isStyleLine } from "./docstyle.ts";
import { t } from "./i18n.ts";

export interface Heading {
  level: number; // 1..6
  text: string;
}

export interface OutlineEntry {
  depth: number; // 0 for the title and the top heading level
  text: string;
}

// fileTitle returns the first comment line of the text above the first cell
// marker, without the shebang and the "#". Without one it returns undefined.
export function fileTitle(preamble: string): string | undefined {
  for (const line of preamble.split("\n")) {
    if (line.startsWith("#!") || isStyleLine(line)) continue;
    const match = /^\s*#+\s*(.*?)\s*$/.exec(line);
    if (match?.[1]) return match[1];
  }
  return undefined;
}

// outlineEntries puts the title, when present, first and the headings after
// it. Heading depth is relative to the smallest level present, so a notebook
// that starts at "##" is not indented.
export function outlineEntries(title: string | undefined, headings: Heading[]): OutlineEntry[] {
  const top = Math.min(...headings.map((h) => h.level));
  const rest = headings.map((h) => ({ depth: h.level - top, text: h.text.trim() }));
  return title === undefined ? rest : [{ depth: 0, text: title }, ...rest];
}

// activeIndex returns the index of the last target whose top is at or above
// the line at offset. Tops are in document order. With no target above the
// line it returns 0.
export function activeIndex(tops: number[], offset: number): number {
  let index = 0;
  tops.forEach((top, i) => {
    if (top <= offset) index = i;
  });
  return index;
}

export class Outline {
  readonly root: HTMLElement;
  private readonly list = document.createElement("ol");
  private links: HTMLAnchorElement[] = [];
  private key = "";
  private active = -1;
  private readonly jump: (index: number) => void;

  constructor(root: HTMLElement, jump: (index: number) => void) {
    this.root = root;
    this.jump = jump;
    const label = document.createElement("div");
    label.className = "outline-label";
    label.textContent = t("header.outline");
    this.root.append(label, this.list);
  }

  render(entries: OutlineEntry[], titled: boolean): void {
    const key = JSON.stringify([titled, entries]);
    if (key === this.key) return;
    this.key = key;
    this.active = -1;
    this.links = entries.map((entry, index) => {
      const link = document.createElement("a");
      link.href = "#";
      link.className = titled && index === 0 ? "outline-entry outline-title" : "outline-entry";
      link.style.setProperty("--depth", String(entry.depth));
      link.title = entry.text;
      link.textContent = entry.text;
      link.addEventListener("click", (event) => {
        event.preventDefault();
        this.jump(index);
      });
      return link;
    });
    this.list.replaceChildren(
      ...this.links.map((link) => {
        const item = document.createElement("li");
        item.append(link);
        return item;
      }),
    );
  }

  setActive(index: number): void {
    if (index === this.active) return;
    this.links[this.active]?.classList.remove("active");
    this.active = index;
    this.links[index]?.classList.add("active");
  }
}
