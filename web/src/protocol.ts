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
  type: "slider" | "number" | "text" | "textarea" | "select" | "checkbox";
  name: string;
  attrs: Record<string, string>;
  line: number;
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
  kind: "form" | "link" | "html" | "text_input";
  attrs: Record<string, string>;
  fields?: { name: string; value: string }[];
  body?: string;
  id?: string;
  value?: string;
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
  bash: BashInfo;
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
  type: "notebook" | "status" | "output" | "clear" | "values" | "error";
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
  error?: string;
}

export interface Size {
  cols: number;
  rows: number;
}

export type ClientMessage =
  | { type: "save"; cells: { id: string; marker: string; body: string }[] }
  | { type: "run"; cell: string; size?: Size }
  | { type: "runAll" }
  | { type: "stop"; cell: string }
  | { type: "widget"; name: string; value: string }
  | { type: "uiValue"; name: string; value: string }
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
