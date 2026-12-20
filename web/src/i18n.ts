// Message catalogs of the web UI. English is complete. Another locale may
// leave messages out; those fall back to English. Messages name their
// parameters in braces: "exit {code}".

export const FALLBACK = "en";

export const en = {
  "app.documentTitle": "{file} · sherry",
  "header.tagFilter": "Show cells by tag",
  "header.outline": "Outline",
  "header.outlineTitle": "Show or hide the outline",
  "header.play": "Play",
  "header.edit": "Edit",
  "header.modeTitle": "Switch between editing and playing",
  "header.undoDelete": "Undo delete",
  "header.runAll": "Run all",
  "header.runAllTitle": "Run every cell",
  "header.theme": "Theme",
  "header.shortcuts": "Keyboard shortcuts",
  "header.settings": "Settings",
  "settings.debug": "Debug",
  "settings.debugTitle": "Show the variables and functions that each cell reads and sets",
  "settings.showHidden": "Show hidden",
  "settings.showHiddenTitle": "Show cells whose condition failed or has not run",
  "conn.connecting": "connecting",
  "conn.open": "connected",
  "conn.closed": "disconnected, reconnecting",
  "outline.label": "Notebook outline",
  "cells.add": "+ Add cell",
  "offline": "Sherry stopped. Run sherry on this file again, and this page reconnects.",
  "bash.label": "bash warning",
  "bash.noAssoc": "bash {version} has no associative arrays. Cells get no {ref}. Start sherry with --bash set to bash 4 or later.",
  "bash.unknown": "The bash version is unknown, so bash may have no associative arrays. Cells get no {ref}. Start sherry with --bash set to bash 4 or later.",
  "error.generic": "error",
  "tags.only": "Show only the cells tagged {tag}",
  "help.global": "Anywhere",
  "help.cell": "In a cell",
  "help.editor": "Editor",
  "help.command": "Command mode (Esc in the editor)",
  "shortcut.run": "Run",
  "shortcut.runAndNext": "Run and go to next cell (new cell at the end)",
  "shortcut.runAndNewAbove": "Run and new cell above",
  "shortcut.focusUp": "Go to previous cell",
  "shortcut.focusDown": "Go to next cell",
  "shortcut.moveUp": "Move cell up",
  "shortcut.moveDown": "Move cell down",
  "shortcut.createAbove": "New cell above",
  "shortcut.createBelow": "New cell below",
  "shortcut.sendToTop": "Send cell to top",
  "shortcut.sendToBottom": "Send cell to bottom",
  "shortcut.delete": "Delete cell (editor: only when empty)",
  "shortcut.split": "Split cell at cursor",
  "shortcut.edit": "Edit cell",
  "shortcut.copy": "Copy cell",
  "shortcut.cut": "Cut cell",
  "shortcut.paste": "Paste cell below",
  "shortcut.undoDelete": "Undo delete cell",
  "shortcut.selectUp": "Select previous cell",
  "shortcut.selectDown": "Select next cell",
  "shortcut.save": "Save file",
  "shortcut.runStale": "Run all stale cells",
  "shortcut.interrupt": "Stop (interrupt) execution",
  "shortcut.focusTop": "Focus top",
  "shortcut.focusBottom": "Focus bottom",
  "shortcut.help": "Show keyboard shortcuts",
  "editor.toggleComment": "Toggle comment",
  "editor.find": "Find and replace",
  "editor.nextMatch": "Add selection to next match",
  "editor.undo": "Undo",
  "editor.redo": "Redo",
  "editor.copyLineUp": "Copy line(s) up",
  "editor.copyLineDown": "Copy line(s) down",
  "editor.commandMode": "Command mode",
  "cell.run": "Run ({keys})",
  "cell.stop": "Stop",
  "cell.moveUp": "Move up",
  "cell.moveDown": "Move down",
  "cell.addBelow": "Add cell below",
  "cell.delete": "Delete cell (click twice)",
  "cell.conflict": "This cell also changed in the file:",
  "cell.keepMine": "Keep mine",
  "cell.useFile": "Use the file",
  "cell.reads": "reads",
  "cell.sets": "sets",
  "cell.unset": "unset",
  "status.waiting": "waiting for {names}",
  "status.cancelled": "cancelled",
  "status.exit": "exit {code}",
  "copy.idle": "Copy",
  "copy.done": "Copied",
  "copy.failed": "Copy failed",
  "copy.title": "Copy to clipboard",
  "ui.unknown": "unknown ui element {kind}",
  "form.send": "Send",
  "form.failed": "request failed: {error}\nThe target must allow CORS for mode=fetch; mode=tab has no such limit.",
  "output.unknownMode": "unknown output mode {mode}",
  "widget.on": "on",
  "widget.off": "off",
  "widget.choose": "choose…",
  "widget.search": "Search…",
} satisfies Record<string, string>;

export type Key = keyof typeof en;
export type Catalog = Partial<Record<Key, string>>;
export type Params = Record<string, string | number>;

// LOCALES maps a BCP 47 language tag to its catalog.
export const LOCALES: Record<string, Catalog> = { [FALLBACK]: en };

// The part before the first "-" or "_": "pt" for "pt-BR".
const base = (tag: string): string => tag.toLowerCase().split(/[-_]/)[0] ?? "";

// pickLocale returns the first wanted tag that available has, compared
// without case; a wanted tag with a region also matches its base language.
// Without a match it returns FALLBACK.
export function pickLocale(wanted: readonly string[], available: readonly string[]): string {
  const lower = new Map(available.map((tag) => [tag.toLowerCase(), tag]));
  for (const tag of wanted) {
    const found = lower.get(tag.toLowerCase()) ?? lower.get(base(tag));
    if (found !== undefined) return found;
  }
  return FALLBACK;
}

const PLACEHOLDER = /\{([A-Za-z0-9_]+)\}/g;

// placeholders returns the parameter names of a message, sorted.
export function placeholders(template: string): string[] {
  return [...new Set([...template.matchAll(PLACEHOLDER)].map((m) => m[1] ?? ""))].sort();
}

// format fills the placeholders that params has and keeps the others.
export function format(template: string, params: Params = {}): string {
  return template.replace(PLACEHOLDER, (whole, name: string) => (Object.hasOwn(params, name) ? String(params[name]) : whole));
}

let catalog: Catalog = en;
let lang = FALLBACK;

export function setLocale(tag: string): void {
  catalog = LOCALES[tag] ?? en;
  lang = LOCALES[tag] ? tag : FALLBACK;
}

export function locale(): string {
  return lang;
}

// t returns the message of key in the current locale, or in English.
export function t(key: Key, params?: Params): string {
  return format(catalog[key] ?? en[key] ?? key, params);
}

// I18N_ATTRS maps a data attribute that names a message to the property
// that gets the message. "" is the text content.
export const I18N_ATTRS = { "data-i18n": "", "data-i18n-title": "title", "data-i18n-aria-label": "aria-label", "data-i18n-placeholder": "placeholder" } as const;

// translateDocument fills the elements of root that name a message.
export function translateDocument(root: ParentNode): void {
  for (const [attr, target] of Object.entries(I18N_ATTRS)) {
    for (const node of root.querySelectorAll<HTMLElement>(`[${attr}]`)) {
      const text = t(node.getAttribute(attr) as Key);
      if (target === "") node.textContent = text;
      else node.setAttribute(target, text);
    }
  }
}
