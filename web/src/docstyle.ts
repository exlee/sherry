// Document style: one comment line above the first cell marker sets the
// theme and the fonts of the page, so the look travels with the file.
//
//	# sherry: theme=light font="Iosevka Aile" mono="Iosevka" size=15
//
// The pure helpers here parse and rewrite the line; main.ts applies it.

export const STYLE_PREFIX = "# sherry:";

// Keys of the style line. font is the text font, mono the code font, size
// the base font size in pixels.
export const STYLE_KEYS = ["theme", "font", "mono", "size", "colors"] as const;
export type StyleKey = (typeof STYLE_KEYS)[number];
export type DocStyle = Partial<Record<StyleKey, string>>;

// Code is this many pixels smaller than the text, as in the default style.
export const CODE_SIZE_DELTA = 1;

const GENERIC_FAMILIES = new Set(["serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "math", "emoji"]);

export function isStyleLine(line: string): boolean {
  return line.startsWith(STYLE_PREFIX);
}

// splitWords splits text on blanks; single or double quotes group a value,
// and a backslash escapes the next character inside double quotes.
export function splitWords(text: string): string[] {
  const out: string[] = [];
  let word = "";
  let started = false;
  let quote = "";
  for (let i = 0; i < text.length; i++) {
    const ch = text[i] as string;
    if (quote) {
      if (ch === quote) quote = "";
      else if (ch === "\\" && quote === '"' && i + 1 < text.length) word += text[++i];
      else word += ch;
    } else if (ch === '"' || ch === "'") {
      quote = ch;
      started = true;
    } else if (/\s/.test(ch)) {
      if (started) out.push(word);
      word = "";
      started = false;
    } else {
      word += ch;
      started = true;
    }
  }
  if (started) out.push(word);
  return out;
}

function quoteValue(value: string): string {
  if (value !== "" && !/[\s"'\\]/.test(value)) return value;
  return `"${value.replace(/[\\"]/g, (ch) => `\\${ch}`)}"`;
}

// parseStyle reads the style line from the text above the first marker.
// Unknown keys and words without "=" are ignored.
export function parseStyle(preamble: string): DocStyle {
  const line = preamble.split("\n").find(isStyleLine);
  const style: DocStyle = {};
  if (line === undefined) return style;
  for (const word of splitWords(line.slice(STYLE_PREFIX.length))) {
    const at = word.indexOf("=");
    if (at <= 0) continue;
    const key = word.slice(0, at);
    if ((STYLE_KEYS as readonly string[]).includes(key)) style[key as StyleKey] = word.slice(at + 1);
  }
  return style;
}

// formatStyle writes the style line, keys in STYLE_KEYS order.
export function formatStyle(style: DocStyle): string {
  const parts = STYLE_KEYS.filter((key) => style[key] !== undefined).map((key) => `${key}=${quoteValue(style[key] as string)}`);
  return [STYLE_PREFIX, ...parts].join(" ");
}

// withStyle returns the preamble with the style line set to style. The
// line keeps its place; a new line goes after the shebang. Other lines
// stay as they are.
export function withStyle(preamble: string, style: DocStyle): string {
  const line = formatStyle(style);
  const lines = preamble.split("\n");
  const at = lines.findIndex(isStyleLine);
  if (at >= 0) {
    lines[at] = line;
    return lines.join("\n");
  }
  if (preamble === "") return line + "\n";
  const after = lines[0]?.startsWith("#!") ? 1 : 0;
  lines.splice(after, 0, line);
  return lines.join("\n");
}

// fontStack turns a font value into a CSS font-family list that ends with
// fallback. Names that are not generic families get quotes.
export function fontStack(value: string, fallback: string): string {
  const names = value
    .split(",")
    .map((name) => name.trim().replace(/^["']|["']$/g, ""))
    .filter((name) => name !== "")
    .map((name) => (GENERIC_FAMILIES.has(name) ? name : `"${name.replace(/["\\]/g, "")}"`));
  return [...names, fallback].join(", ");
}

// fontSize returns the size in pixels, or undefined when value is not a
// positive number.
export function fontSize(value: string | undefined): number | undefined {
  if (value === undefined || !/^\d+(\.\d+)?(px)?$/.test(value.trim())) return undefined;
  const size = Number.parseFloat(value);
  return size > CODE_SIZE_DELTA ? size : undefined;
}

// Prefix of a terminal color in the colors value; other names are UI colors.
export const TERMINAL_PREFIX = "term.";

const COLOR_RE = /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;

// withColors returns theme with the colors of the colors value on top:
// "name=#rrggbb" pairs split by blanks or commas, as in
// colors="accent=#ff8800 bg=#101010 term.red=#cc0000". Names that the theme
// does not have and values that are not hex colors are ignored.
export function withColors<T extends { ui: Record<string, string>; terminal: Record<string, string> }>(theme: T, colors: string | undefined): T {
  if (!colors) return theme;
  const ui = { ...theme.ui };
  const terminal = { ...theme.terminal };
  for (const pair of colors.split(/[\s,]+/)) {
    const at = pair.indexOf("=");
    const name = pair.slice(0, at);
    const color = pair.slice(at + 1);
    if (at <= 0 || !COLOR_RE.test(color)) continue;
    const terminalName = name.startsWith(TERMINAL_PREFIX) ? name.slice(TERMINAL_PREFIX.length) : "";
    if (terminalName && Object.hasOwn(terminal, terminalName)) terminal[terminalName] = color;
    else if (Object.hasOwn(ui, name)) ui[name] = color;
  }
  return { ...theme, ui, terminal };
}
