// Output views: styled text for plain cells, xterm.js for PTY cells.

import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { COLORS, Parser, type Style } from "./ansi.ts";
import { Block } from "./blocks.ts";
import { copyButton, linesText } from "./copy.ts";
import { renderElement } from "./elements.ts";
import { isMode, ModeSplitter, step, TEXT_STATE, type Mode } from "./modes.ts";
import type { Size, Stream, Theme, UIElement } from "./protocol.ts";
import { t } from "./i18n.ts";

// MAX_LINES bounds the rendered lines of one cell output.
const MAX_LINES = 5000;

function colorValue(color: string): string {
  return COLORS.includes(color) ? `var(--term-${color})` : color;
}

function styleSpan(text: string, style: Style, stderr: boolean): HTMLElement {
  const span = document.createElement("span");
  span.textContent = text;
  if (stderr) span.className = "stderr";
  if (style.fg) span.style.color = colorValue(style.fg);
  if (style.bg) span.style.backgroundColor = colorValue(style.bg);
  if (style.bold) span.style.fontWeight = "bold";
  if (style.dim) span.style.opacity = "0.7";
  if (style.italic) span.style.fontStyle = "italic";
  if (style.underline) span.style.textDecoration = "underline";
  return span;
}

export class TextOutput {
  readonly root = document.createElement("div");
  private parsers = new Map<Stream, Parser>();
  private decoders = new Map<Stream, TextDecoder>();
  private line: HTMLElement | null = null;
  private lines = 0;
  private modes = new ModeSplitter();
  private block: Block | null = null;
  private state = TEXT_STATE;
  private focused: { id: string; value: string; start: number | null; end: number | null } | null = null;

  // copy copies the plain text lines, stdout and stderr, without the blocks.
  private readonly copy = copyButton(() =>
    linesText(Array.from(this.root.querySelectorAll<HTMLElement>(":scope > .line"), (line) => line.textContent ?? "")),
  );

  constructor() {
    this.root.className = "output text-output";
  }

  clear(): void {
    this.keepFocus();
    this.root.replaceChildren();
    this.parsers.clear();
    this.decoders.clear();
    this.line = null;
    this.lines = 0;
    this.modes = new ModeSplitter();
    this.block = null;
    this.state = TEXT_STATE;
  }

  write(stream: Stream, bytes: Uint8Array): void {
    let decoder = this.decoders.get(stream);
    if (!decoder) this.decoders.set(stream, (decoder = new TextDecoder("utf-8")));
    let parser = this.parsers.get(stream);
    if (!parser) this.parsers.set(stream, (parser = new Parser()));
    const text = decoder.decode(bytes, { stream: true });
    if (stream === "stderr") {
      this.writeText(parser, text, true);
      return;
    }
    for (const event of this.modes.feed(text)) {
      const next = step(this.state, event);
      this.state = next.state;
      if (event.kind === "mode" && !isMode(event.mode)) this.note(t("output.unknownMode", { mode: event.mode }), "note-error");
      if (next.changed) this.startBlock(next.state.mode);
      else this.writeOut(parser, event.kind === "text" ? event.text : event.kind === "end" ? event.line : "");
    }
  }

  private writeOut(parser: Parser, text: string): void {
    if (this.block) this.block.append(text);
    else this.writeText(parser, text, false);
  }

  // startBlock starts a block for the stdout text that follows a mode change.
  private startBlock(mode: Mode): void {
    this.line = null;
    this.block = null;
    if (mode === "text") return;
    this.block = new Block(mode);
    this.root.append(this.block.root);
  }

  private writeText(parser: Parser, text: string, stderr: boolean): void {
    for (const segment of parser.feed(text)) {
      if (segment.kind === "newline") {
        this.currentLine();
        this.line = null;
      } else if (segment.kind === "return") {
        this.currentLine().replaceChildren();
      } else {
        this.currentLine().append(styleSpan(segment.text, segment.style, stderr));
      }
    }
  }

  element(element: UIElement): void {
    this.line = null;
    const box = document.createElement("div");
    box.className = "ui-element";
    box.append(renderElement(element));
    this.root.append(box);
    this.restoreFocus(box);
  }

  // keepFocus remembers the focused `sherry ui` input before a rerun clears
  // the output, so typing goes on in the input of the rerun.
  private keepFocus(): void {
    const active = document.activeElement;
    if (!(active instanceof HTMLInputElement) || !active.dataset.input || !this.root.contains(active)) return;
    this.focused = { id: active.dataset.input, value: active.value, start: active.selectionStart, end: active.selectionEnd };
  }

  private restoreFocus(box: HTMLElement): void {
    const focused = this.focused;
    const input = box.querySelector<HTMLInputElement>("input[data-input]");
    if (!focused || !input || input.dataset.input !== focused.id) return;
    this.focused = null;
    // The typed text wins: keys pressed after the send are not in the run.
    input.value = focused.value;
    input.focus();
    input.setSelectionRange(focused.start, focused.end);
  }

  note(text: string, cls: string): void {
    this.line = null;
    const div = document.createElement("div");
    div.className = cls;
    div.textContent = text;
    this.root.append(div);
  }

  private currentLine(): HTMLElement {
    if (this.line) return this.line;
    const line = document.createElement("div");
    line.className = "line";
    if (!this.copy.isConnected) this.root.prepend(this.copy);
    this.root.append(line);
    this.line = line;
    if (++this.lines > MAX_LINES) {
      this.root.querySelector(".line")?.remove();
      this.lines--;
    }
    return line;
  }
}

// The OSC number of `sherry ui`; see internal/uiproto.
const SHERRY_OSC = 7777;

export class TerminalOutput {
  readonly root = document.createElement("div");
  private readonly term: Terminal;
  private readonly fit = new FitAddon();
  private readonly elements = document.createElement("div");
  private readonly observer: ResizeObserver;

  constructor(theme: Theme | undefined, onInput: (data: Uint8Array) => void, onResize: (size: Size) => void) {
    this.root.className = "output terminal-output";
    const host = document.createElement("div");
    host.className = "terminal-host";
    this.elements.className = "terminal-elements";
    this.root.append(host, this.elements);

    this.term = new Terminal({
      ...terminalFont(),
      cursorBlink: true,
      convertEol: false,
      scrollback: 5000,
      theme: theme?.terminal,
    });
    this.term.loadAddon(this.fit);
    this.term.open(host);

    const encoder = new TextEncoder();
    this.term.onData((data) => onInput(encoder.encode(data)));
    this.term.onBinary((data) => onInput(Uint8Array.from(data, (c) => c.charCodeAt(0))));
    this.term.onResize(({ cols, rows }) => onResize({ cols, rows }));
    this.term.parser.registerOscHandler(SHERRY_OSC, (payload) => {
      try {
        const element = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(payload), (c) => c.charCodeAt(0)))) as UIElement;
        const box = document.createElement("div");
        box.className = "ui-element";
        box.append(renderElement(element));
        this.elements.append(box);
      } catch {
        // A broken element is dropped, like any unknown OSC sequence.
      }
      return true;
    });

    this.observer = new ResizeObserver(() => this.resize());
    this.observer.observe(host);
  }

  size(): Size {
    this.resize();
    return { cols: this.term.cols, rows: this.term.rows };
  }

  write(bytes: Uint8Array): void {
    this.term.write(bytes);
  }

  clear(): void {
    this.term.reset();
    this.elements.replaceChildren();
  }

  focus(): void {
    this.term.focus();
  }

  setTheme(theme: Theme): void {
    this.term.options.theme = theme.terminal;
  }

  setFont(): void {
    Object.assign(this.term.options, terminalFont());
    this.resize();
  }

  dispose(): void {
    this.observer.disconnect();
    this.term.dispose();
  }

  private resize(): void {
    if (this.root.isConnected && this.root.offsetParent !== null) this.fit.fit();
  }
}

// Code size before the stylesheet loads.
const DEFAULT_CODE_SIZE = 13;

// terminalFont reads the code font and size from the page variables.
function terminalFont(): { fontFamily: string; fontSize: number } {
  const css = getComputedStyle(document.documentElement);
  return {
    fontFamily: css.getPropertyValue("--mono").trim() || "monospace",
    fontSize: Number.parseFloat(css.getPropertyValue("--code-size")) || DEFAULT_CODE_SIZE,
  };
}
