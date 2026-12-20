// One notebook cell: marker line, editor, widgets and output.

import { EditorState, RangeSetBuilder, Transaction } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, keymap, lineNumbers, drawSelection, highlightActiveLine, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { HighlightStyle, StreamLanguage, bracketMatching, syntaxHighlighting } from "@codemirror/language";
import { shell } from "@codemirror/legacy-modes/mode/shell";
import { tags } from "@lezer/highlight";
import { search, searchKeymap } from "@codemirror/search";
import { display, isMac } from "./shortcuts.ts";
import { t } from "./i18n.ts";
import { decodeBase64, type CellView, type KernelEvent, type Size, type Theme } from "./protocol.ts";
import { TerminalOutput, TextOutput } from "./output.ts";
import { WidgetPanel, type SetValue } from "./widgets.ts";
import { isAnonymous } from "./anonymous.ts";
import { conditionPassed } from "./condition.ts";
import { statusText } from "./status.ts";
import type { LocalCell, Source, Text } from "./merge.ts";

const highlight = HighlightStyle.define([
  { tag: tags.keyword, color: "var(--keyword)" },
  { tag: [tags.string, tags.special(tags.string)], color: "var(--string)" },
  { tag: [tags.comment, tags.lineComment], color: "var(--comment)", fontStyle: "italic" },
  { tag: [tags.variableName, tags.special(tags.variableName), tags.definition(tags.variableName)], color: "var(--variable)" },
  { tag: [tags.number, tags.atom], color: "var(--number)" },
  { tag: [tags.operator, tags.standard(tags.variableName), tags.attributeName], color: "var(--operator)" },
]);

// Editor colors come from the sherry theme variables. The rules live in an
// EditorView.theme so that they take precedence over the CodeMirror base
// theme, which otherwise wins on focus (white gutter, bigger font).
const editorTheme = EditorView.theme({
  "&": { borderTop: "1px solid var(--border)", fontSize: "var(--code-size)" },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--mono)" },
  ".cm-gutters": { background: "var(--surface)", color: "var(--muted)", borderRight: "1px solid var(--border)" },
  ".cm-activeLine": { background: "color-mix(in srgb, var(--surfaceAlt) 60%, transparent)" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--accent)" },
  "& .cm-selectionBackground, &.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": { background: "var(--selection)" },
  ".cm-panels": { background: "var(--surfaceAlt)", color: "var(--text)", borderColor: "var(--border)" },
  ".cm-textfield": { background: "var(--surface)", color: "var(--text)", border: "1px solid var(--border)" },
  ".cm-button": { backgroundImage: "none", background: "var(--surfaceAlt)", color: "var(--text)", border: "1px solid var(--border)" },
  ".cm-searchMatch": { background: "color-mix(in srgb, var(--warning) 30%, transparent)" },
  ".cm-widget-line": { background: "color-mix(in srgb, var(--accent) 10%, transparent)" },
});

const WIDGET_LINE =/^\s*#\s*@[A-Za-z]+/;
const widgetLine = Decoration.line({ class: "cm-widget-line" });

// Marks "# @widget" lines, so they read as declarations, not comments.
const widgetLines = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = this.build(view);
    }
    update(update: ViewUpdate) {
      if (update.docChanged || update.viewportChanged) this.decorations = this.build(update.view);
    }
    build(view: EditorView): DecorationSet {
      const builder = new RangeSetBuilder<Decoration>();
      for (const { from, to } of view.visibleRanges) {
        for (let pos = from; pos <= to; ) {
          const line = view.state.doc.lineAt(pos);
          if (WIDGET_LINE.test(line.text)) builder.add(line.from, line.from, widgetLine);
          pos = line.to + 1;
        }
      }
      return builder.finish();
    }
  },
  { decorations: (plugin) => plugin.decorations },
);

export interface CellHost {
  changed(): void;
  run(cell: Cell): void;
  stop(cell: Cell): void;
  remove(cell: Cell): void;
  move(cell: Cell, delta: number): void;
  addAfter(cell: Cell): void;
  input(cell: Cell, data: Uint8Array): void;
  resize(cell: Cell, size: Size): void;
  save(): void;
  setValue: SetValue;
  // invalidValues maps widget names to the message of a rejected value.
  invalidValues(): Record<string, string>;
  theme(): Theme | undefined;
}

function button(label: string, title: string, onClick: () => void, cls = "btn"): HTMLButtonElement {
  const node = document.createElement("button");
  node.className = cls;
  node.textContent = label;
  node.title = title;
  node.type = "button";
  node.addEventListener("click", onClick);
  return node;
}

function chip(text: string, cls: string, title?: string): HTMLElement {
  const node = document.createElement("span");
  node.className = `chip ${cls}`;
  node.textContent = text;
  if (title) node.title = title;
  return node;
}

export class Cell {
  readonly root = document.createElement("section");
  view: CellView;
  private readonly marker = document.createElement("input");
  private readonly status = document.createElement("span");
  private condPassed = false;
  private readonly tagList = document.createElement("span");
  private tagsKey = "";
  private readonly inputs = document.createElement("div");
  private readonly outputs = document.createElement("div");
  private readonly errors = document.createElement("div");
  // Shows theirs, the version in the file, until the user picks a side.
  private readonly conflict = document.createElement("div");
  private theirs: Text | undefined;
  private readonly editor: EditorView;
  private readonly widgets: WidgetPanel;
  private readonly runButton: HTMLButtonElement;
  private readonly outputHost = document.createElement("div");
  private text = new TextOutput();
  // stale is set between the clear of a rerun and its first output. The old
  // output stays on screen until then, so a rerun does not flicker.
  private stale = false;
  private terminal: TerminalOutput | null = null;
  private deleteArmed = 0;
  // Last rendered content; equal keys skip a rebuild.
  private widgetKey = "";
  private depsKey = "";
  private errorsKey: string | null = null;

  constructor(view: CellView, private readonly host: CellHost, values: Record<string, string>) {
    this.view = view;
    this.root.className = "cell";
    // Command mode focuses the cell itself.
    this.root.tabIndex = -1;

    const head = document.createElement("div");
    head.className = "cell-head";
    this.marker.className = "marker";
    this.marker.spellcheck = false;
    this.marker.value = view.marker.replace(/\r?\n$/, "");
    this.marker.addEventListener("input", () => host.changed());
    this.status.className = "status";
    this.tagList.className = "cell-tags";
    this.runButton = button("▶", t("cell.run", { keys: display("Mod-Enter", isMac(navigator.platform)) }), () => host.run(this), "btn run");
    const tools = document.createElement("div");
    tools.className = "cell-tools";
    tools.append(
      button("■", t("cell.stop"), () => host.stop(this)),
      button("↑", t("cell.moveUp"), () => host.move(this, -1)),
      button("↓", t("cell.moveDown"), () => host.move(this, 1)),
      button("+", t("cell.addBelow"), () => host.addAfter(this)),
      button("✕", t("cell.delete"), () => this.armDelete()),
    );
    head.append(this.runButton, this.marker, this.tagList, this.status, tools);

    const deps = document.createElement("div");
    deps.className = "deps";
    this.inputs.className = "dep-list";
    this.outputs.className = "dep-list";
    deps.append(this.inputs, this.outputs);
    this.errors.className = "cell-errors";
    this.conflict.className = "cell-conflict";
    this.conflict.hidden = true;

    this.editor = new EditorView({
      parent: document.createElement("div"),
      state: EditorState.create({
        doc: view.body,
        extensions: [
          editorTheme,
          lineNumbers(),
          history(),
          drawSelection(),
          highlightActiveLine(),
          bracketMatching(),
          StreamLanguage.define(shell),
          syntaxHighlighting(highlight),
          widgetLines,
          search({ top: true }),
          EditorView.lineWrapping,
          keymap.of([
            // Run, save and cell keys are in shortcuts.ts.
            indentWithTab,
            ...searchKeymap,
            ...defaultKeymap,
            ...historyKeymap,
          ]),
          EditorView.updateListener.of((update) => {
            if (update.docChanged) host.changed();
          }),
        ],
      }),
    });
    this.editor.dom.classList.add("editor");

    this.widgets = new WidgetPanel(host.setValue, () => host.invalidValues());
    this.outputHost.className = "output-host";
    this.outputHost.append(this.text.root);

    this.root.append(head, this.widgets.root, deps, this.errors, this.conflict, this.editor.dom, this.outputHost);
    this.update(view, values);
    this.replay(view);
  }

  get tags(): string[] {
    return this.view.tags ?? [];
  }

  // setFiltered hides the cell when the tag filter leaves it out.
  setFiltered(out: boolean): void {
    this.root.classList.toggle("filtered-out", out);
  }

  get id(): string {
    return this.view.id;
  }

  source(): Source {
    const marker = this.marker.value.trim() === "" ? "" : this.marker.value + "\n";
    return { id: this.view.id, marker, body: this.editor.state.doc.toString() };
  }

  // local is the cell as typed, with the open conflict.
  local(): LocalCell {
    return { ...this.source(), ...(this.theirs && { theirs: this.theirs }) };
  }

  // saved is the cell as a save writes it. An open conflict keeps the
  // version in the file.
  saved(): Source {
    return { ...this.source(), ...this.theirs };
  }

  get conflicted(): boolean {
    return this.theirs !== undefined;
  }

  // merge takes the result of a merge with a change made outside this tab.
  merge(cell: LocalCell): void {
    this.view = { ...this.view, id: cell.id };
    const marker = cell.marker.replace(/\r?\n$/, "");
    if (this.source().marker !== cell.marker) this.marker.value = marker;
    this.setBody(cell.body, false);
    this.setConflict(cell.theirs);
  }

  // reset replaces the output with the one in view, from a new connection.
  reset(view: CellView): void {
    this.stale = false;
    this.condPassed = false;
    this.text.clear();
    this.terminal?.clear();
    this.view.log = view.log;
    this.renderStatus();
    this.replay(view);
  }

  // setBody changes only the text that differs, so the cursor stays.
  setBody(body: string, undoable = true): void {
    const old = this.editor.state.doc.toString();
    if (old === body) return;
    const limit = Math.min(old.length, body.length);
    let from = 0;
    while (from < limit && old[from] === body[from]) from++;
    let tail = 0;
    while (tail < limit - from && old[old.length - 1 - tail] === body[body.length - 1 - tail]) tail++;
    this.editor.dispatch({
      changes: { from, to: old.length - tail, insert: body.slice(from, body.length - tail) },
      annotations: Transaction.addToHistory.of(undoable),
    });
  }

  private setConflict(theirs: Text | undefined): void {
    this.theirs = theirs;
    this.conflict.hidden = !theirs;
    this.renderRunButton();
    if (!theirs) {
      this.conflict.replaceChildren();
      return;
    }
    const resolve = (text: Text): void => {
      this.merge({ id: this.id, ...text });
      this.host.save();
      this.focus();
    };
    this.conflict.replaceChildren(
      Object.assign(document.createElement("span"), { textContent: t("cell.conflict") }),
      button(t("cell.keepMine"), "", () => resolve(this.source())),
      button(t("cell.useFile"), "", () => resolve(theirs)),
      Object.assign(document.createElement("pre"), { textContent: theirs.marker + theirs.body }),
    );
  }

  private renderRunButton(): void {
    this.runButton.disabled = this.view.analysis.statements === 0 || this.conflicted;
  }

  // update applies server metadata. The editor text stays as typed.
  update(view: CellView, values: Record<string, string>): void {
    const log = this.view.log;
    this.view = { ...view, log };
    const kind = view.header.kind;
    this.root.dataset.kind = kind;
    this.renderRunButton();
    // Saves echo the notebook back on every edit. Rebuild only what changed,
    // or the page flickers and focused widgets lose focus.
    const widgets = view.widgets ?? [];
    const widgetKey = JSON.stringify(widgets.map(({ type, name, attrs, pending }) => [type, name, attrs, pending]));
    if (widgetKey !== this.widgetKey) {
      this.widgetKey = widgetKey;
      this.widgets.render(widgets, values);
    }
    this.renderStatus();
    this.renderErrors();
    this.renderTags();
    if (kind === "pty" && !this.terminal) this.ensureTerminal();
  }

  values(values: Record<string, string>): void {
    this.widgets.update(values);
  }

  // deps shows the inputs bound to earlier producers and the outputs.
  deps(known: Set<string>, knownFuncs: Set<string>): void {
    const a = this.view.analysis;
    const ins = (a.inputs ?? []).filter((name) => known.has(name));
    const calls = (a.calls ?? []).filter((name) => knownFuncs.has(name));
    const depsKey = JSON.stringify([ins, calls, this.view.outputs]);
    if (depsKey === this.depsKey) return;
    this.depsKey = depsKey;
    this.inputs.replaceChildren();
    if (ins.length || calls.length) this.inputs.append(chip(t("cell.reads"), "label"));
    for (const name of ins) this.inputs.append(chip(`$${name}`, "in"));
    for (const name of calls) this.inputs.append(chip(`${name}()`, "in"));

    this.outputs.replaceChildren();
    const outs = this.view.outputs;
    if (outs.length) {
      this.outputs.append(chip(t("cell.sets"), "label"));
      for (const out of outs) {
        const text = out.func ? `${out.name}()` : `$${out.name}`;
        const cls = out.unset ? "out unset" : out.exported ? "out exported" : "out";
        this.outputs.append(chip(text, cls, out.decl ?? t("cell.unset")));
      }
    }
  }

  // producers returns the names this cell makes visible to later cells.
  producers(): { vars: string[]; funcs: string[] } {
    const vars = new Set<string>(this.view.analysis.assigns ?? []);
    const funcs = new Set<string>(this.view.analysis.functions ?? []);
    for (const out of this.view.outputs) (out.func ? funcs : vars).add(out.name);
    for (const widget of this.view.widgets ?? []) vars.add(widget.name);
    return { vars: [...vars], funcs: [...funcs] };
  }

  event(event: KernelEvent): void {
    switch (event.type) {
      case "widgets":
        this.update({ ...this.view, widgets: event.widgets ?? [], widgetErrors: event.widgetErrors ?? [] }, this.widgets.values);
        break;
      case "clear":
        this.view.log = [];
        this.stale = true;
        this.renderStatus();
        break;
      case "output":
        this.freshen();
        this.view.log.push({ stream: event.stream ?? "stdout", data: event.data, element: event.element });
        this.writeEntry(event.stream ?? "stdout", event.data, event.element);
        if (this.view.log.length === 1) this.renderStatus();
        break;
      case "status":
        this.view.status = event.status ?? this.view.status;
        this.view.exit = event.exit;
        if (event.outputs) this.view.outputs = event.outputs;
        this.view.missing = event.missing;
        if (event.status !== "running" && event.status !== "queued") this.freshen();
        this.renderStatus();
        if (event.status === "running") this.terminal?.focus();
        break;
      case "error":
        this.freshen();
        this.text.note(event.error ?? "error", "note-error");
        break;
    }
  }

  terminalSize(): Size | undefined {
    return this.terminal?.size();
  }

  setTheme(theme: Theme): void {
    this.terminal?.setTheme(theme);
  }

  // setFont applies the font variables of the page to the terminal.
  setFont(): void {
    this.terminal?.setFont();
  }

  // setPlay makes the marker read-only; CSS hides the code in play mode.
  setPlay(play: boolean): void {
    this.marker.readOnly = play;
  }

  focus(): void {
    this.editor.focus();
    this.root.scrollIntoView({ block: "nearest" });
  }

  // select enters command mode on this cell.
  select(): void {
    this.root.focus();
    this.root.scrollIntoView({ block: "nearest" });
  }

  isEmpty(): boolean {
    return this.editor.state.doc.length === 0;
  }

  inEditor(node: Element | null): boolean {
    return node !== null && this.editor.dom.contains(node);
  }

  // splitAtCursor removes the text after the cursor and returns it.
  splitAtCursor(): string {
    const text = this.editor.state.doc.toString();
    const head = this.editor.state.selection.main.head;
    const after = text.slice(head).replace(/^[ \t]*\n/, "");
    this.setBody(text.slice(0, head).replace(/\s*$/, "\n"));
    return after;
  }

  dispose(): void {
    this.terminal?.dispose();
    this.editor.destroy();
  }

  private replay(view: CellView): void {
    for (const entry of view.log) this.writeEntry(entry.stream, entry.data, entry.element);
  }

  private writeEntry(stream: string, data: string | undefined, element: KernelEvent["element"]): void {
    if (stream === "pty") {
      this.ensureTerminal().write(decodeBase64(data));
      return;
    }
    if (data) this.text.write(stream === "stderr" ? "stderr" : "stdout", decodeBase64(data));
    if (element) this.text.element(element);
  }

  private ensureTerminal(): TerminalOutput {
    if (this.terminal) return this.terminal;
    this.terminal = new TerminalOutput(
      this.host.theme(),
      (data) => this.host.input(this, data),
      (size) => this.host.resize(this, size),
    );
    this.outputHost.prepend(this.terminal.root);
    return this.terminal;
  }

  // freshen drops the old output once the rerun has something to show or ends.
  private freshen(): void {
    if (!this.stale) return;
    this.stale = false;
    this.text.clear();
    this.terminal?.clear();
  }

  private renderStatus(): void {
    const { status } = this.view;
    this.root.dataset.status = status;
    this.root.toggleAttribute("data-anonymous", isAnonymous(this.view));
    this.condPassed = conditionPassed(this.condPassed, this.view);
    this.root.toggleAttribute("data-undecided", !this.condPassed && status !== "hidden");
    this.status.textContent = statusText(this.view);
  }

  private renderTags(): void {
    const key = this.tags.join("\n");
    if (key === this.tagsKey) return;
    this.tagsKey = key;
    this.tagList.replaceChildren(...this.tags.map((tag) => chip(tag, "tag")));
  }

  private renderErrors(): void {
    const messages: string[] = [];
    if (this.view.headerError) messages.push(`marker: ${this.view.headerError}`);
    if (this.view.analysis.error) messages.push(this.view.analysis.error);
    for (const error of this.view.widgetErrors ?? []) messages.push(`line ${error.line + 1}: ${error.error}`);
    const errorsKey = messages.join("\n");
    if (errorsKey === this.errorsKey) return;
    this.errorsKey = errorsKey;
    this.errors.replaceChildren(...messages.map((text) => Object.assign(document.createElement("div"), { textContent: text })));
    this.errors.hidden = messages.length === 0;
  }

  private armDelete(): void {
    if (this.deleteArmed && Date.now() - this.deleteArmed < 2000) {
      this.host.remove(this);
      return;
    }
    this.deleteArmed = Date.now();
    this.root.classList.add("delete-armed");
    window.setTimeout(() => this.root.classList.remove("delete-armed"), 2000);
  }
}
