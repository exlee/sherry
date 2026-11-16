// Notebook outline: one clickable entry per cell, with the entry of the cell
// in view marked active. The pure helpers carry the logic; Outline only
// renders.

import type { CellView, Kind, Status } from "./protocol.ts";

export interface OutlineEntry {
  id: string;
  label: string;
  kind: Kind;
  status: Status;
}

export type OutlineSource = Pick<CellView, "id" | "header" | "status">;

// outlineEntries names each cell by its marker name. Unnamed cells get the
// kind and their 1-based position.
export function outlineEntries(views: OutlineSource[]): OutlineEntry[] {
  return views.map((view, index) => ({
    id: view.id,
    label: view.header.name.trim() || `${view.header.kind} ${index + 1}`,
    kind: view.header.kind,
    status: view.status,
  }));
}

// activeIndex returns the index of the first box whose bottom is below the
// line at offset, or the last box when every box is above the line. Boxes
// are in document order. An empty list gives -1.
export function activeIndex(boxes: { bottom: number }[], offset: number): number {
  if (boxes.length === 0) return -1;
  const index = boxes.findIndex((box) => box.bottom > offset);
  return index < 0 ? boxes.length - 1 : index;
}

export class Outline {
  readonly root: HTMLElement;
  private readonly list = document.createElement("ol");
  private items = new Map<string, HTMLAnchorElement>();
  private key = "";
  private active = "";
  private readonly jump: (id: string) => void;

  constructor(root: HTMLElement, jump: (id: string) => void) {
    this.root = root;
    this.jump = jump;
    const title = document.createElement("div");
    title.className = "outline-title";
    title.textContent = "Outline";
    this.root.append(title, this.list);
  }

  render(entries: OutlineEntry[]): void {
    const key = JSON.stringify(entries);
    if (key === this.key) return;
    this.key = key;
    this.items = new Map();
    this.list.replaceChildren(
      ...entries.map((entry) => {
        const link = document.createElement("a");
        link.href = `#${entry.id}`;
        link.className = "outline-entry";
        link.dataset.kind = entry.kind;
        link.dataset.status = entry.status;
        link.title = `${entry.label} · ${entry.status}`;
        link.textContent = entry.label;
        link.addEventListener("click", (event) => {
          event.preventDefault();
          this.jump(entry.id);
        });
        this.items.set(entry.id, link);
        const item = document.createElement("li");
        item.append(link);
        return item;
      }),
    );
    this.items.get(this.active)?.classList.add("active");
  }

  setActive(id: string): void {
    if (id === this.active) return;
    this.items.get(this.active)?.classList.remove("active");
    this.active = id;
    this.items.get(id)?.classList.add("active");
  }
}
