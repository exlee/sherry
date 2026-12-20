// Keyboard shortcuts, copied from marimo (frontend/src/core/hotkeys/hotkeys.ts).
//
// Bindings use the CodeMirror notation: "Mod-Shift-k". Mod is Cmd on macOS
// and Ctrl elsewhere. The table feeds both the key handler and the help
// dialog, so the two never disagree.

// Scope says where a shortcut applies:
//   global:  anywhere on the page
//   cell:    focus is inside a cell (editor, widget, marker or the cell itself)
//   command: command mode, the cell itself has focus (Escape in the editor)
import { t } from "./i18n.ts";

export type Scope = "global" | "cell" | "command";

export type Action =
  | "run"
  | "runAndNext"
  | "runAndNewAbove"
  | "focusUp"
  | "focusDown"
  | "moveUp"
  | "moveDown"
  | "createAbove"
  | "createBelow"
  | "sendToTop"
  | "sendToBottom"
  | "delete"
  | "undoDelete"
  | "split"
  | "edit"
  | "copy"
  | "cut"
  | "paste"
  | "save"
  | "runStale"
  | "interrupt"
  | "focusTop"
  | "focusBottom"
  | "help";

export interface Shortcut {
  action: Action;
  scope: Scope;
  keys: string[];
  label: string;
}

export function shortcuts(): Shortcut[] {
  return [
    { action: "run", scope: "cell", keys: ["Mod-Enter"], label: t("shortcut.run") },
    { action: "runAndNext", scope: "cell", keys: ["Shift-Enter"], label: t("shortcut.runAndNext") },
    { action: "runAndNewAbove", scope: "cell", keys: ["Mod-Shift-Enter"], label: t("shortcut.runAndNewAbove") },
    { action: "focusUp", scope: "cell", keys: ["Mod-Shift-k"], label: t("shortcut.focusUp") },
    { action: "focusDown", scope: "cell", keys: ["Mod-Shift-j"], label: t("shortcut.focusDown") },
    { action: "moveUp", scope: "cell", keys: ["Mod-Shift-9"], label: t("shortcut.moveUp") },
    { action: "moveDown", scope: "cell", keys: ["Mod-Shift-0"], label: t("shortcut.moveDown") },
    { action: "createAbove", scope: "cell", keys: ["Mod-Shift-o"], label: t("shortcut.createAbove") },
    { action: "createBelow", scope: "cell", keys: ["Mod-Shift-p"], label: t("shortcut.createBelow") },
    { action: "sendToTop", scope: "cell", keys: ["Mod-Shift-1"], label: t("shortcut.sendToTop") },
    { action: "sendToBottom", scope: "cell", keys: ["Mod-Shift-2"], label: t("shortcut.sendToBottom") },
    { action: "delete", scope: "cell", keys: ["Shift-Backspace"], label: t("shortcut.delete") },
    { action: "split", scope: "cell", keys: ["Mod-Shift-'"], label: t("shortcut.split") },
    { action: "edit", scope: "command", keys: ["Enter"], label: t("shortcut.edit") },
    { action: "createAbove", scope: "command", keys: ["a"], label: t("shortcut.createAbove") },
    { action: "createBelow", scope: "command", keys: ["b"], label: t("shortcut.createBelow") },
    { action: "copy", scope: "command", keys: ["c"], label: t("shortcut.copy") },
    { action: "cut", scope: "command", keys: ["x"], label: t("shortcut.cut") },
    { action: "paste", scope: "command", keys: ["v"], label: t("shortcut.paste") },
    { action: "undoDelete", scope: "command", keys: ["z"], label: t("shortcut.undoDelete") },
    { action: "focusUp", scope: "command", keys: ["ArrowUp", "k"], label: t("shortcut.selectUp") },
    { action: "focusDown", scope: "command", keys: ["ArrowDown", "j"], label: t("shortcut.selectDown") },
    { action: "save", scope: "global", keys: ["Mod-s"], label: t("shortcut.save") },
    { action: "runStale", scope: "global", keys: ["Mod-Shift-r"], label: t("shortcut.runStale") },
    { action: "interrupt", scope: "global", keys: ["Mod-i"], label: t("shortcut.interrupt") },
    { action: "focusTop", scope: "global", keys: ["Mod-Shift-f"], label: t("shortcut.focusTop") },
    { action: "focusBottom", scope: "global", keys: ["Mod-Shift-g"], label: t("shortcut.focusBottom") },
    { action: "help", scope: "global", keys: ["Mod-Shift-h"], label: t("shortcut.help") },
  ];
}

// Editor shortcuts that CodeMirror handles. Listed for the help dialog only.
export function editorShortcuts(): { keys: string[]; label: string }[] {
  return [
    { keys: ["Mod-/"], label: t("editor.toggleComment") },
    { keys: ["Mod-f"], label: t("editor.find") },
    { keys: ["Mod-d"], label: t("editor.nextMatch") },
    { keys: ["Mod-z"], label: t("editor.undo") },
    { keys: ["Mod-Shift-z"], label: t("editor.redo") },
    { keys: ["Alt-Shift-ArrowUp"], label: t("editor.copyLineUp") },
    { keys: ["Alt-Shift-ArrowDown"], label: t("editor.copyLineDown") },
    { keys: ["Escape"], label: t("editor.commandMode") },
  ];
}

export interface KeyLike {
  key: string;
  code: string;
  metaKey: boolean;
  ctrlKey: boolean;
  altKey: boolean;
  shiftKey: boolean;
}

interface Binding {
  key: string;
  meta: boolean;
  ctrl: boolean;
  alt: boolean;
  shift: boolean;
}

// Physical keys whose character changes with Shift or the layout.
const CODE_KEYS: Record<string, string> = {
  Quote: "'",
  Slash: "/",
  Backslash: "\\",
  Backquote: "`",
  BracketLeft: "[",
  BracketRight: "]",
  Period: ".",
  Comma: ",",
  Semicolon: ";",
  Minus: "-",
  Equal: "=",
};

// keyName returns the base key of an event: Shift-9 is "9", not "(".
export function keyName(event: KeyLike): string {
  const letter = /^Key([A-Z])$/.exec(event.code)?.[1];
  if (letter) return letter.toLowerCase();
  const digit = /^Digit([0-9])$/.exec(event.code)?.[1];
  if (digit) return digit;
  const mapped = CODE_KEYS[event.code];
  if (mapped) return mapped;
  return event.key.length === 1 ? event.key.toLowerCase() : event.key;
}

export function parseBinding(binding: string, mac: boolean): Binding {
  // The key is the last part; "Mod-Shift--" would end in "-".
  const cut = binding.endsWith("--") ? binding.length - 1 : binding.lastIndexOf("-") + 1;
  const key = binding.slice(cut);
  const mods = binding.slice(0, Math.max(cut - 1, 0)).split("-").filter(Boolean);
  const result: Binding = { key: key.length === 1 ? key.toLowerCase() : key, meta: false, ctrl: false, alt: false, shift: false };
  for (const mod of mods) {
    if (mod === "Mod") {
      if (mac) result.meta = true;
      else result.ctrl = true;
    } else if (mod === "Cmd" || mod === "Meta") result.meta = true;
    else if (mod === "Ctrl") result.ctrl = true;
    else if (mod === "Alt") result.alt = true;
    else if (mod === "Shift") result.shift = true;
    else throw new Error(`unknown modifier ${mod} in ${binding}`);
  }
  return result;
}

export function matches(binding: string, event: KeyLike, mac: boolean): boolean {
  const b = parseBinding(binding, mac);
  return (
    b.key === keyName(event) &&
    b.meta === event.metaKey &&
    b.ctrl === event.ctrlKey &&
    b.alt === event.altKey &&
    b.shift === event.shiftKey
  );
}

// modifierCount counts the modifiers of a binding.
export function modifierCount(binding: string, mac: boolean): number {
  const b = parseBinding(binding, mac);
  return [b.meta, b.ctrl, b.alt, b.shift].filter(Boolean).length;
}

// find returns the shortcut for an event among the active scopes. In a
// terminal only bindings with two or more modifiers apply, so that keys like
// Ctrl-i (Tab) and Shift-Enter reach the program.
export function find(event: KeyLike, scopes: Scope[], mac: boolean, terminal = false): Shortcut | undefined {
  return shortcuts().find(
    (s) =>
      scopes.includes(s.scope) &&
      s.keys.some((key) => (!terminal || modifierCount(key, mac) >= 2) && matches(key, event, mac)),
  );
}

const MAC_SYMBOLS: Record<string, string> = { Mod: "⌘", Cmd: "⌘", Ctrl: "⌃", Alt: "⌥", Shift: "⇧" };
const KEY_NAMES: Record<string, string> = { ArrowUp: "↑", ArrowDown: "↓", Backspace: "⌫", Enter: "↵", Escape: "Esc" };

// display formats a binding for people: "⌘⇧K" on macOS, "Ctrl+Shift+K" elsewhere.
export function display(binding: string, mac: boolean): string {
  const cut = binding.endsWith("--") ? binding.length - 1 : binding.lastIndexOf("-") + 1;
  const mods = binding.slice(0, Math.max(cut - 1, 0)).split("-").filter(Boolean);
  const raw = binding.slice(cut);
  const key = KEY_NAMES[raw] ?? (raw.length === 1 ? raw.toUpperCase() : raw);
  if (mac) return mods.map((mod) => MAC_SYMBOLS[mod] ?? mod).join("") + key;
  return [...mods.map((mod) => (mod === "Mod" ? "Ctrl" : mod)), key].join("+");
}

export function isMac(platform: string): boolean {
  return /Mac|iPhone|iPad/.test(platform);
}
