// A small ANSI parser for the output of plain cells. It keeps SGR styles
// (colors, bold, italic, underline), turns carriage returns into line resets
// and drops every other escape sequence.

export interface Style {
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
  italic?: boolean;
  underline?: boolean;
}

export type Segment =
  | { kind: "text"; text: string; style: Style }
  | { kind: "newline" }
  | { kind: "return" };

const ESC = "\x1b";

// Names of the 16 base colors; the page maps them to theme colors.
export const COLORS = [
  "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow",
  "brightBlue", "brightMagenta", "brightCyan", "brightWhite",
];

function color256(n: number): string {
  if (n < 16) return COLORS[n] ?? "";
  if (n < 232) {
    const v = n - 16;
    const level = (x: number) => (x === 0 ? 0 : 55 + x * 40);
    return `rgb(${level(Math.floor(v / 36))},${level(Math.floor(v / 6) % 6)},${level(v % 6)})`;
  }
  const gray = 8 + (n - 232) * 10;
  return `rgb(${gray},${gray},${gray})`;
}

export function applySGR(style: Style, params: number[]): Style {
  const next: Style = { ...style };
  if (params.length === 0) params = [0];
  for (let i = 0; i < params.length; i++) {
    const p = params[i] ?? 0;
    if (p === 0) {
      for (const key of Object.keys(next)) delete next[key as keyof Style];
    } else if (p === 1) next.bold = true;
    else if (p === 2) next.dim = true;
    else if (p === 3) next.italic = true;
    else if (p === 4) next.underline = true;
    else if (p === 22) { delete next.bold; delete next.dim; }
    else if (p === 23) delete next.italic;
    else if (p === 24) delete next.underline;
    else if (p >= 30 && p <= 37) next.fg = COLORS[p - 30];
    else if (p >= 90 && p <= 97) next.fg = COLORS[p - 90 + 8];
    else if (p >= 40 && p <= 47) next.bg = COLORS[p - 40];
    else if (p >= 100 && p <= 107) next.bg = COLORS[p - 100 + 8];
    else if (p === 39) delete next.fg;
    else if (p === 49) delete next.bg;
    else if ((p === 38 || p === 48) && params[i + 1] === 5) {
      const value = color256(params[i + 2] ?? 0);
      if (p === 38) next.fg = value; else next.bg = value;
      i += 2;
    } else if ((p === 38 || p === 48) && params[i + 1] === 2) {
      const value = `rgb(${params[i + 2] ?? 0},${params[i + 3] ?? 0},${params[i + 4] ?? 0})`;
      if (p === 38) next.fg = value; else next.bg = value;
      i += 4;
    }
  }
  return next;
}

// Parser is stateful so that a sequence split across chunks still parses.
export class Parser {
  private pending = "";
  private style: Style = {};

  feed(chunk: string): Segment[] {
    const data = this.pending + chunk;
    this.pending = "";
    const out: Segment[] = [];
    let text = "";
    const flush = () => {
      if (text) out.push({ kind: "text", text, style: { ...this.style } });
      text = "";
    };

    for (let i = 0; i < data.length; i++) {
      const ch = data[i];
      if (ch === "\n") {
        flush();
        out.push({ kind: "newline" });
      } else if (ch === "\r") {
        if (i + 1 >= data.length) {
          // A CR at the end of a chunk may start a CRLF.
          flush();
          this.pending = "\r";
          return out;
        }
        if (data[i + 1] !== "\n") {
          flush();
          out.push({ kind: "return" });
        }
      } else if (ch === ESC) {
        const end = sequenceEnd(data, i);
        if (end < 0) {
          flush();
          this.pending = data.slice(i);
          return out;
        }
        const seq = data.slice(i, end);
        if (seq.startsWith(ESC + "[") && seq.endsWith("m")) {
          flush();
          const params = seq.slice(2, -1).split(/[;:]/).filter((s) => s !== "").map(Number);
          this.style = applySGR(this.style, params.filter((n) => Number.isFinite(n)));
        }
        i = end - 1;
      } else {
        text += ch;
      }
    }
    flush();
    return out;
  }

  flush(): Segment[] {
    const rest = this.pending;
    this.pending = "";
    if (rest === "\r") return [{ kind: "return" }];
    return [];
  }
}

// MAX_SEQUENCE bounds an escape sequence; longer ones are dropped as text.
const MAX_SEQUENCE = 4096;

// sequenceEnd returns the index after the escape sequence at i, or -1 when
// the sequence is not complete yet.
export function sequenceEnd(data: string, i: number): number {
  const next = data[i + 1];
  if (next === undefined) return -1;
  if (next === "[") {
    for (let j = i + 2; j < data.length && j - i < MAX_SEQUENCE; j++) {
      const code = data.charCodeAt(j);
      if (code >= 0x40 && code <= 0x7e) return j + 1;
    }
    return data.length - i >= MAX_SEQUENCE ? i + 1 : -1;
  }
  if (next === "]" || next === "P" || next === "_" || next === "^") {
    for (let j = i + 2; j < data.length && j - i < MAX_SEQUENCE; j++) {
      if (data[j] === "\x07") return j + 1;
      if (data[j] === ESC && data[j + 1] === "\\") return j + 2;
      if (data[j] === ESC && j + 1 >= data.length) return -1;
    }
    return data.length - i >= MAX_SEQUENCE ? i + 1 : -1;
  }
  return i + 2;
}
