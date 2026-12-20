// Types of the WebSocket protocol. They mirror internal/kernel and
// internal/server.

export type Kind = "cell" | "setup" | "pty";
export type Status = "idle" | "queued" | "running" | "done" | "failed" | "stale" | "cancelled" | "hidden" | "waiting";
export type Stream = "stdout" | "stderr" | "pty";

export interface Header {
  kind: Kind;
  name: string;
  attrs: Record<string, string>;
  cond?: string;
}

export interface Widget {
  type: "slider" | "number" | "text" | "textarea" | "checkbox" | "toggle" | "option" | "radio" | "multiselect";
  name: string;
  attrs: Record<string, string>;
  // Attributes with an expansion, as shell text.
  exprs?: Record<string, string>;
  // Set while an expression has no value; the widget has no value either.
  pending?: boolean;
  // Parsed options= of option, radio and multiselect widgets.
  choices?: Choice[] | null;
  line: number;
}

export interface Choice {
  value: string;
  label: string;
}

export interface Analysis {
  inputs: string[] | null;
  assigns: string[] | null;
  functions: string[] | null;
  calls: string[] | null;
  statements: number;
  error?: string;
}

export interface OutputVar {
  name: string;
  func?: boolean;
  exported?: boolean;
  unset?: boolean;
  decl?: string;
}

export interface UIElement {
  kind: "form" | "link" | "html";
  attrs: Record<string, string>;
  fields?: { name: string; value: string }[];
  body?: string;
}

export interface LogEntry {
  stream: Stream;
  data?: string; // base64
  element?: UIElement;
}

export interface CellView {
  id: string;
  marker: string;
  body: string;
  header: Header;
  tags: string[] | null;
  headerError?: string;
  widgets: Widget[] | null;
  widgetErrors?: { line: number; error: string }[] | null;
  analysis: Analysis;
  status: Status;
  exit?: number;
  outputs: OutputVar[];
  // Unset required inputs of a waiting cell.
  missing?: string[] | null;
  log: LogEntry[];
}

export interface Snapshot {
  file: string;
  cells: CellView[];
  values: Record<string, string>;
  // Widget names mapped to the message of a rejected value.
  invalid?: Record<string, string> | null;
  bash: BashInfo;
  // Number of changes of the cells, and the client that made the last one;
  // no author for a change in the file.
  rev: number;
  author?: string;
}

export interface BashInfo {
  version: string;
  assoc: boolean;
}

export interface Theme {
  name: string;
  dark: boolean;
  ui: Record<string, string>;
  terminal: Record<string, string>;
}

export interface Hello {
  type: "hello";
  notebook: Snapshot;
  themes: Theme[];
  theme: string;
  play: boolean;
}

export interface KernelEvent {
  type: "notebook" | "status" | "output" | "clear" | "values" | "error" | "widgets";
  cell?: string;
  stream?: Stream;
  data?: string;
  element?: UIElement;
  status?: Status;
  exit?: number;
  outputs?: OutputVar[];
  missing?: string[];
  notebook?: Snapshot;
  values?: Record<string, string>;
  invalid?: Record<string, string> | null;
  widgets?: Widget[] | null;
  widgetErrors?: { line: number; error: string }[] | null;
  error?: string;
}

export interface Size {
  cols: number;
  rows: number;
}

export type ClientMessage =
  | { type: "save"; client: string; base: number; cells: { id: string; marker: string; body: string }[] }
  | { type: "run"; cell: string; size?: Size }
  | { type: "runAll"; tags: string[] }
  | { type: "tags"; tags: string[] }
  | { type: "stop"; cell: string }
  | { type: "widget"; name: string; value: string }
  | { type: "input"; cell: string; data: string }
  | { type: "resize"; cell: string; size: Size };

export function decodeBase64(data: string | undefined): Uint8Array {
  if (!data) return new Uint8Array();
  const raw = atob(data);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

export function encodeBase64(bytes: Uint8Array): string {
  let raw = "";
  for (const byte of bytes) raw += String.fromCharCode(byte);
  return btoa(raw);
}
