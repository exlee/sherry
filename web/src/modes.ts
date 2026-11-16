// Output modes: a stdout line `%% output: MODE` switches how the rest of the
// output renders. `sherry render MODE` prints these lines around its input; see
// internal/uiproto.

// MARKER starts a mode line. Mirrors uiproto.OutputMarker.
export const MARKER = "%% output:";

// MODES lists the output modes. Mirrors uiproto.OutputModes.
export const MODES = ["text", "markdown", "html", "json", "csv"] as const;
export type Mode = (typeof MODES)[number];

// MAX_MARKER bounds a line that the splitter holds back as a possible marker.
const MAX_MARKER = 256;

export type ModeEvent = { kind: "text"; text: string } | { kind: "mode"; mode: string };

// parseMarker returns the mode name of a marker line, or null.
export function parseMarker(line: string): string | null {
  const trimmed = line.replace(/\r$/, "").trim();
  if (!trimmed.startsWith(MARKER)) return null;
  const mode = trimmed.slice(MARKER.length).trim();
  return /^[\w-]+$/.test(mode) ? mode : null;
}

export function isMode(name: string): name is Mode {
  return (MODES as readonly string[]).includes(name);
}

// ModeSplitter separates marker lines from the text of a stream. The result
// does not depend on how the stream is cut into chunks.
export class ModeSplitter {
  private pending = "";
  private lineStart = true;

  feed(chunk: string): ModeEvent[] {
    const data = this.pending + chunk;
    this.pending = "";
    const out: ModeEvent[] = [];
    let i = 0;
    while (i < data.length) {
      const nl = data.indexOf("\n", i);
      const end = nl < 0 ? data.length : nl + 1;
      const line = data.slice(i, end);
      if (!this.lineStart) {
        pushText(out, line);
      } else if (nl < 0) {
        if (couldBeMarker(line)) {
          this.pending = line;
          return out;
        }
        pushText(out, line);
      } else {
        const mode = parseMarker(line.slice(0, -1));
        if (mode === null) pushText(out, line);
        else out.push({ kind: "mode", mode });
      }
      this.lineStart = nl >= 0;
      i = end;
    }
    return out;
  }

  flush(): ModeEvent[] {
    const rest = this.pending;
    this.pending = "";
    if (!rest) return [];
    const mode = parseMarker(rest);
    this.lineStart = false;
    return [mode === null ? { kind: "text", text: rest } : { kind: "mode", mode }];
  }
}

function couldBeMarker(line: string): boolean {
  if (line.length > MAX_MARKER) return false;
  const trimmed = line.trimStart();
  return MARKER.startsWith(trimmed) || trimmed.startsWith(MARKER);
}

function pushText(out: ModeEvent[], text: string): void {
  if (!text) return;
  const last = out[out.length - 1];
  if (last?.kind === "text") last.text += text;
  else out.push({ kind: "text", text });
}

// prettyJSON formats a JSON document, or one JSON value per line. It returns
// null while the text does not parse.
export function prettyJSON(text: string): string | null {
  if (!text.trim()) return "";
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    // Not one document; try one value per line.
  }
  const lines = text.split("\n").filter((line) => line.trim());
  try {
    return lines.map((line) => JSON.stringify(JSON.parse(line), null, 2)).join("\n");
  } catch {
    return null;
  }
}

// parseCSV splits RFC 4180 CSV into rows of fields. A missing closing quote
// keeps the rest of the text in the last field.
export function parseCSV(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let quoted = false;
  let touched = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        field += '"';
        i++;
      } else if (c === '"') {
        quoted = false;
      } else {
        field += c;
      }
    } else if (c === '"') {
      quoted = true;
      touched = true;
    } else if (c === ",") {
      row.push(field);
      field = "";
      touched = true;
    } else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      row.push(field);
      rows.push(row);
      row = [];
      field = "";
      touched = false;
    } else {
      field += c;
      touched = true;
    }
  }
  if (touched || field) {
    row.push(field);
    rows.push(row);
  }
  return rows;
}
