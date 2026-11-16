// Keyboard shortcuts, copied from marimo (frontend/src/core/hotkeys/hotkeys.ts).
//
// Bindings use the CodeMirror notation: "Mod-Shift-k". Mod is Cmd on macOS
// and Ctrl elsewhere. The table feeds both the key handler and the help
// dialog, so the two never disagree.

// Scope says where a shortcut applies:
//   global:  anywhere on the page
//   cell:    focus is inside a cell (editor, widget, marker or the cell itself)
//   command: command mode, the cell itself has focus (Escape in the editor)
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
    { action: "run", scope: "cell", keys: ["Mod-Enter"], label: "Run" },
    { action: "runAndNext", scope: "cell", keys: ["Shift-Enter"], label: "Run and go to next cell (new cell at the end)" },
    { action: "runAndNewAbove", scope: "cell", keys: ["Mod-Shift-Enter"], label: "Run and new cell above" },
    { action: "focusUp", scope: "cell", keys: ["Mod-Shift-k"], label: "Go to previous cell" },
    { action: "focusDown", scope: "cell", keys: ["Mod-Shift-j"], label: "Go to next cell" },
    { action: "moveUp", scope: "cell", keys: ["Mod-Shift-9"], label: "Move cell up" },
    { action: "moveDown", scope: "cell", keys: ["Mod-Shift-0"], label: "Move cell down" },
    { action: "createAbove", scope: "cell", keys: ["Mod-Shift-o"], label: "New cell above" },
    { action: "createBelow", scope: "cell", keys: ["Mod-Shift-p"], label: "New cell below" },
    { action: "sendToTop", scope: "cell", keys: ["Mod-Shift-1"], label: "Send cell to top" },
    { action: "sendToBottom", scope: "cell", keys: ["Mod-Shift-2"], label: "Send cell to bottom" },
    { action: "delete", scope: "cell", keys: ["Shift-Backspace"], label: "Delete cell (editor: only when empty)" },
    { action: "split", scope: "cell", keys: ["Mod-Shift-'"], label: "Split cell at cursor" },
    { action: "edit", scope: "command", keys: ["Enter"], label: "Edit cell" },
    { action: "createAbove", scope: "command", keys: ["a"], label: "New cell above" },
    { action: "createBelow", scope: "command", keys: ["b"], label: "New cell below" },
    { action: "copy", scope: "command", keys: ["c"], label: "Copy cell" },
    { action: "cut", scope: "command", keys: ["x"], label: "Cut cell" },
    { action: "paste", scope: "command", keys: ["v"], label: "Paste cell below" },
    { action: "focusUp", scope: "command", keys: ["ArrowUp", "k"], label: "Select previous cell" },
    { action: "focusDown", scope: "command", keys: ["ArrowDown", "j"], label: "Select next cell" },
    { action: "save", scope: "global", keys: ["Mod-s"], label: "Save file" },
    { action: "runStale", scope: "global", keys: ["Mod-Shift-r"], label: "Run all stale cells" },
    { action: "interrupt", scope: "global", keys: ["Mod-i"], label: "Stop (interrupt) execution" },
    { action: "focusTop", scope: "global", keys: ["Mod-Shift-f"], label: "Focus top" },
    { action: "focusBottom", scope: "global", keys: ["Mod-Shift-g"], label: "Focus bottom" },
    { action: "help", scope: "global", keys: ["Mod-Shift-h"], label: "Show keyboard shortcuts" },
  ];
}

// Editor shortcuts that CodeMirror handles. Listed for the help dialog only.
export function editorShortcuts(): { keys: string[]; label: string }[] {
  return [
    { keys: ["Mod-/"], label: "Toggle comment" },
    { keys: ["Mod-f"], label: "Find and replace" },
    { keys: ["Mod-d"], label: "Add selection to next match" },
    { keys: ["Mod-z"], label: "Undo" },
    { keys: ["Mod-Shift-z"], label: "Redo" },
    { keys: ["Alt-Shift-ArrowUp"], label: "Copy line(s) up" },
    { keys: ["Alt-Shift-ArrowDown"], label: "Copy line(s) down" },
    { keys: ["Escape"], label: "Command mode" },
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
