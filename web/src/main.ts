import "@xterm/xterm/css/xterm.css";
import "./style.css";
import { MARKDOWN_RENDERED } from "./blocks.ts";
import { bashWarning } from "./bash.ts";
import { Cell, type CellHost } from "./cell.ts";
import { display, editorShortcuts, find, isMac, shortcuts, type Action, type Scope } from "./shortcuts.ts";
import { Outline, activeIndex, fileTitle, outlineEntries } from "./outline.ts";
import { shortName } from "./names.ts";
import { playRuns } from "./status.ts";
import { LOCALES, locale, pickLocale, setLocale, t, translateDocument } from "./i18n.ts";
import { lastShared, merge, pairById, pairByText, sameNotebook, type Source } from "./merge.ts";
import { allTags, formatHash, parseHash, shown } from "./tags.ts";
import { CODE_SIZE_DELTA, fontSize, fontStack, parseStyle, withColors, withStyle, type DocStyle } from "./docstyle.ts";
import { encodeBase64, type BashInfo, type CellView, type ClientMessage, type Hello, type KernelEvent, type Size, type Snapshot, type Theme } from "./protocol.ts";

// Delay between the last edit and the save.
const SAVE_DELAY = 600;
// Reconnect backoff bounds.
const RECONNECT_MIN = 250;
// Stays below ReuseWait in main.go, so that a restarted sherry finds the tab.
const RECONNECT_MAX = 1000;
const THEME_KEY = "sherry.theme";
const OUTLINE_KEY = "sherry.outline";
const DEBUG_KEY = "sherry.debug";
const SHOW_HIDDEN_KEY = "sherry.show-hidden";
// Headings of rendered markdown output that make the outline.
const HEADINGS = ".output-markdown :is(h1, h2, h3, h4, h5, h6)";
// A heading counts as reached this many pixels below the header.
const SPY_SLACK = 16;
// Width below which the outline starts hidden; it overlays the cells there.
const OUTLINE_MIN_WIDTH = 900;

// Shortcuts that work in play mode.
const PLAY_ACTIONS: ReadonlySet<Action> = new Set<Action>(["run", "runStale", "interrupt", "focusTop", "focusBottom", "focusUp", "focusDown", "copy", "help"]);

function storageGet(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function storageSet(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Private windows may refuse storage; the theme then lasts one visit.
  }
}

// applyFonts sets the font variables from the document style; base holds
// the stylesheet values, which stay the fallback.
function applyFonts(style: DocStyle, base: { sans: string; mono: string }): void {
  const root = document.documentElement.style;
  const set = (name: string, value: string | undefined): void => {
    if (value === undefined) root.removeProperty(name);
    else root.setProperty(name, value);
  };
  set("--sans", style.font ? fontStack(style.font, base.sans) : undefined);
  set("--mono", style.mono ? fontStack(style.mono, base.mono) : undefined);
  const size = fontSize(style.size);
  set("--font-size", size === undefined ? undefined : `${size}px`);
  set("--code-size", size === undefined ? undefined : `${size - CODE_SIZE_DELTA}px`);
}

function applyTheme(theme: Theme): void {
  const root = document.documentElement;
  for (const [key, value] of Object.entries(theme.ui)) root.style.setProperty(`--${key}`, value);
  for (const [key, value] of Object.entries(theme.terminal)) root.style.setProperty(`--term-${key}`, value);
  root.style.colorScheme = theme.dark ? "dark" : "light";
}

// DeletedCell is a cell that undo can bring back at index.
interface DeletedCell {
  index: number;
  marker: string;
  body: string;
}

function randomId(prefix: string): string {
  return `${prefix}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
}

class App implements CellHost {
  private socket: WebSocket | null = null;
  // Names this connection in saves; "" until the kernel sent the notebook,
  // because a save before that could write old cells over the file.
  private client = "";
  // Last notebook revision from the kernel, and its cells with the saves of
  // this tab that the kernel confirmed.
  private rev = 0;
  private base: Source[] = [];
  // Saves that the kernel has not confirmed, oldest first.
  private sent: Source[][] = [];
  // Set while a change made outside this tab goes into the editors.
  private merging = false;
  private deleted: DeletedCell[] = [];
  private cells: Cell[] = [];
  private values: Record<string, string> = {};
  private invalid: Record<string, string> = {};
  private themes: Theme[] = [];
  private current: Theme | undefined;
  // Theme of `--theme`, used when neither the document nor the browser picks one.
  private defaultTheme = "";
  // Style line of the document as last applied.
  private style = "";
  // colors value of the style line, applied on top of every theme.
  private colors: string | undefined;
  private readonly baseFonts = {
    sans: getComputedStyle(document.documentElement).getPropertyValue("--sans").trim(),
    mono: getComputedStyle(document.documentElement).getPropertyValue("--mono").trim(),
  };
  private saveTimer = 0;
  private reconnectDelay = RECONNECT_MIN;
  private readonly list = document.getElementById("cells") as HTMLElement;
  private readonly file = document.getElementById("file") as HTMLElement;
  private readonly conn = document.getElementById("conn") as HTMLElement;
  private readonly offline = document.getElementById("offline") as HTMLElement;
  private readonly themeSelect = document.getElementById("theme") as HTMLSelectElement;
  private readonly errorBar = document.getElementById("error") as HTMLElement;
  private readonly bashWarning = document.getElementById("bash-warning") as HTMLElement;
  private readonly help = document.getElementById("help") as HTMLDialogElement;
  private readonly mac = isMac(navigator.platform);
  // Cell copied or cut in command mode.
  private clipboard: { marker: string; body: string } | null = null;
  private readonly header = document.querySelector("header.top") as HTMLElement;
  private readonly outlineToggle = document.getElementById("outline-toggle") as HTMLButtonElement;
  private readonly outline = new Outline(document.getElementById("outline") as HTMLElement, (index) => this.jump(index));
  private spyFrame = 0;
  private outlineFrame = 0;
  // titled is true when the outline starts with the file title entry.
  private titled = false;
  // Scroll targets of the outline entries after the title.
  private headings: HTMLElement[] = [];
  private readonly undoButton = document.getElementById("undo-delete") as HTMLButtonElement;
  private readonly modeButton = document.getElementById("mode") as HTMLButtonElement;
  private play = false;
  // Locked: `sherry play` serves the page; the mode cannot change.
  private locked = false;
  private readonly tagFilter = document.getElementById("tag-filter") as HTMLElement;
  // Selected tags; empty shows every cell.
  private selected = parseHash(location.hash);

  start(): void {
    this.modeButton.addEventListener("click", () => {
      this.setPlay(!this.play);
      // Play mode shows only output: run the cells that have none yet.
      if (this.play) for (const c of playRuns(this.cells, (cell) => cell.view.status)) this.run(c);
    });
    document.getElementById("run-all")?.addEventListener("click", () => this.send({ type: "runAll", tags: [...this.selected] }));
    document.getElementById("add")?.addEventListener("click", () => this.addAfter(this.cells[this.cells.length - 1]));
    this.themeSelect.addEventListener("change", () => this.chooseTheme(this.themeSelect.value));
    // Capture phase: shortcuts win over the editor and the terminal.
    window.addEventListener("keydown", (event) => this.key(event), true);
    document.getElementById("shortcuts")?.addEventListener("click", () => this.toggleHelp());
    this.help.addEventListener("click", (event) => {
      if (event.target === this.help) this.help.close();
    });
    this.undoButton.addEventListener("click", () => this.undoDelete());
    window.addEventListener("beforeunload", (event) => {
      this.flushSave();
      if (this.unsaved()) event.preventDefault();
    });
    this.outlineToggle.addEventListener("click", () => this.showOutline(!document.body.classList.contains("outline-open"), true));
    this.startSettings();
    const stored = storageGet(OUTLINE_KEY);
    this.showOutline(stored === null ? window.innerWidth >= OUTLINE_MIN_WIDTH : stored === "1", false);
    new ResizeObserver(() => document.documentElement.style.setProperty("--header-h", `${this.header.offsetHeight}px`)).observe(this.header);
    window.addEventListener("scroll", () => this.scheduleSpy(), { passive: true });
    window.addEventListener("resize", () => this.scheduleSpy());
    // Markdown blocks render on their own schedule; see blocks.ts.
    this.list.addEventListener(MARKDOWN_RENDERED, () => this.scheduleOutline());
    window.addEventListener("hashchange", () => {
      this.selected = parseHash(location.hash);
      this.renderFilter();
      this.sendTags();
    });
    this.connect();
  }

  // CellHost

  changed(): void {
    if (this.merging) return;
    clearTimeout(this.saveTimer);
    this.saveTimer = window.setTimeout(() => this.save(), SAVE_DELAY);
  }

  save(): void {
    clearTimeout(this.saveTimer);
    this.saveTimer = 0;
    // Without a connection the edits stay in the editors; hello merges them.
    if (this.client && this.socket?.readyState === WebSocket.OPEN) {
      const cells = this.cells.map((cell) => cell.saved());
      this.sent.push(cells);
      this.send({ type: "save", client: this.client, base: this.rev, cells });
    }
    this.applyStyle();
  }

  // unsaved reports edits that a closed page would lose.
  private unsaved(): boolean {
    if (this.cells.some((cell) => cell.conflicted)) return true;
    return !this.client && !sameNotebook(this.cells.map((cell) => cell.source()), this.base);
  }

  run(cell: Cell): void {
    // The kernel has the version in the file, not the one on screen.
    if (cell.conflicted) return;
    this.flushSave();
    const size = cell.view.header.kind === "pty" ? cell.terminalSize() : undefined;
    this.send({ type: "run", cell: cell.id, size });
  }

  stop(cell: Cell): void {
    this.send({ type: "stop", cell: cell.id });
  }

  remove(cell: Cell): void {
    const { marker, body } = cell.source();
    this.deleted.push({ index: this.cells.indexOf(cell), marker, body });
    this.undoButton.hidden = false;
    this.cells = this.cells.filter((c) => c !== cell);
    cell.root.remove();
    cell.dispose();
    this.renderDeps();
    this.save();
  }

  // undoDelete brings back the cell that was deleted or cut last.
  private undoDelete(): void {
    const last = this.deleted.pop();
    this.undoButton.hidden = this.deleted.length === 0;
    if (last) this.insert(Math.min(last.index, this.cells.length), last.marker, last.body, false).select();
  }

  move(cell: Cell, delta: number): void {
    const index = this.cells.indexOf(cell);
    const target = index + delta;
    if (index < 0 || target < 0 || target >= this.cells.length) return;
    this.cells.splice(index, 1);
    this.cells.splice(target, 0, cell);
    this.renderOrder();
    this.save();
  }

  addAfter(after: Cell | undefined): void {
    this.insert(after ? this.cells.indexOf(after) + 1 : this.cells.length);
  }

  // insert adds a cell at index and starts editing it.
  private insert(index: number, marker = `### ${shortName(new Set(this.cells.map((c) => c.view.header.name)))}:\n`, body = "", focus = true): Cell {
    const view: CellView = {
      id: randomId("n"),
      marker,
      body,
      header: { kind: "cell", name: "", attrs: {} },
      tags: [],
      widgets: [],
      analysis: { inputs: [], assigns: [], functions: [], calls: [], statements: 0 },
      status: "idle",
      outputs: [],
      log: [],
    };
    const cell = new Cell(view, this, this.values);
    this.cells.splice(index, 0, cell);
    this.renderOrder();
    if (focus) cell.focus();
    this.save();
    return cell;
  }

  // Shortcuts

  private key(event: KeyboardEvent): void {
    if (event.defaultPrevented || event.isComposing) return;
    const active = document.activeElement;
    const cell = this.cells.find((c) => c.root.contains(active));
    const command = cell !== undefined && active === cell.root;
    if (event.key === "Escape" && cell?.inEditor(active) && !event.metaKey && !event.ctrlKey && !event.altKey) {
      // The search panel lives in the editor; Escape there closes it.
      if (active?.closest(".cm-panels")) return;
      event.preventDefault();
      cell.select();
      return;
    }
    const scopes: Scope[] = ["global"];
    if (cell) scopes.push("cell");
    if (command) scopes.push("command");
    const terminal = Boolean(active?.closest(".xterm"));
    const shortcut = find(event, scopes, this.mac, terminal);
    if (!shortcut || !this.act(shortcut.action, cell, command, active)) return;
    event.preventDefault();
    event.stopPropagation();
  }

  // act runs an action. It returns false when the key should keep its
  // normal meaning.
  private act(action: Action, cell: Cell | undefined, command: boolean, active: Element | null): boolean {
    // Play mode leaves the notebook as it is: no edits, no new or moved cells.
    if (this.play && !PLAY_ACTIONS.has(action)) return false;
    const index = cell ? this.cells.indexOf(cell) : -1;
    const at = (i: number): Cell | undefined => this.cells[i];
    // Keep the mode: command mode selects, edit mode edits.
    const go = (target: Cell | undefined): void => {
      if (!target) return;
      if (command) target.select();
      else target.focus();
    };
    switch (action) {
      case "save":
        this.save();
        return true;
      case "runStale":
        for (const c of this.cells) if (c.view.status === "stale") this.run(c);
        return true;
      case "interrupt":
        for (const c of this.cells) if (c.view.status === "running" || c.view.status === "queued") this.stop(c);
        return true;
      case "focusTop":
        go(at(0));
        return true;
      case "focusBottom":
        go(at(this.cells.length - 1));
        return true;
      case "help":
        this.toggleHelp();
        return true;
    }
    if (!cell) return false;
    switch (action) {
      case "run":
        this.run(cell);
        return true;
      case "runAndNext":
        this.run(cell);
        if (index === this.cells.length - 1) this.insert(index + 1);
        else go(at(index + 1));
        return true;
      case "runAndNewAbove":
        this.run(cell);
        this.insert(index);
        return true;
      case "focusUp":
        go(at(index - 1));
        return true;
      case "focusDown":
        go(at(index + 1));
        return true;
      case "moveUp":
      case "moveDown":
        this.move(cell, action === "moveUp" ? -1 : 1);
        this.refocus(cell, command);
        return true;
      case "sendToTop":
      case "sendToBottom":
        this.move(cell, (action === "sendToTop" ? 0 : this.cells.length - 1) - index);
        this.refocus(cell, command);
        return true;
      case "createAbove":
        this.insert(index);
        return true;
      case "createBelow":
        this.insert(index + 1);
        return true;
      case "delete":
        if (!command && !(cell.inEditor(active) && cell.isEmpty())) return false;
        this.remove(cell);
        go(at(Math.min(index, this.cells.length - 1)));
        return true;
      case "split": {
        if (!cell.inEditor(active)) return false;
        const rest = cell.splitAtCursor();
        this.changed();
        this.insert(index + 1, undefined, rest);
        return true;
      }
      case "edit":
        cell.focus();
        return true;
      case "copy":
      case "cut": {
        const { marker, body } = cell.source();
        this.clipboard = { marker, body };
        void navigator.clipboard?.writeText(marker + body).catch(() => undefined);
        if (action === "cut") {
          this.remove(cell);
          go(at(Math.min(index, this.cells.length - 1)));
        }
        return true;
      }
      case "paste":
        if (!this.clipboard) return true;
        this.insert(index + 1, this.clipboard.marker, this.clipboard.body).select();
        return true;
      case "undoDelete":
        this.undoDelete();
        return true;
    }
    return false;
  }

  // refocus restores focus after a move; replaceChildren drops it.
  private refocus(cell: Cell, command: boolean): void {
    if (command) cell.select();
    else cell.focus();
  }

  private toggleHelp(): void {
    if (this.help.open) {
      this.help.close();
      return;
    }
    const row = (keys: string[], label: string): HTMLElement => {
      const tr = document.createElement("tr");
      const keyCell = document.createElement("td");
      for (const key of keys) keyCell.append(Object.assign(document.createElement("kbd"), { textContent: display(key, this.mac) }));
      tr.append(keyCell, Object.assign(document.createElement("td"), { textContent: label }));
      return tr;
    };
    const section = (title: string, rows: HTMLElement[]): HTMLElement[] => {
      const table = document.createElement("table");
      table.append(...rows);
      return [Object.assign(document.createElement("h3"), { textContent: title }), table];
    };
    const all = shortcuts();
    const of = (scope: Scope) => all.filter((s) => s.scope === scope).map((s) => row(s.keys, s.label));
    this.help.replaceChildren(
      Object.assign(document.createElement("h2"), { textContent: t("header.shortcuts") }),
      ...section(t("help.global"), of("global")),
      ...section(t("help.cell"), of("cell")),
      ...section(t("help.editor"), editorShortcuts().map((s) => row(s.keys, s.label))),
      ...section(t("help.command"), of("command")),
    );
    this.help.showModal();
  }

  input(cell: Cell, data: Uint8Array): void {
    this.send({ type: "input", cell: cell.id, data: encodeBase64(data) });
  }

  resize(cell: Cell, size: Size): void {
    this.send({ type: "resize", cell: cell.id, size });
  }

  setValue = (name: string, value: string): void => {
    this.send({ type: "widget", name, value });
  };

  invalidValues(): Record<string, string> {
    return this.invalid;
  }

  theme(): Theme | undefined {
    return this.current;
  }

  // Connection

  private connect(): void {
    const scheme = location.protocol === "https:" ? "wss" : "ws";
    const socket = new WebSocket(`${scheme}://${location.host}/ws`);
    this.socket = socket;
    socket.addEventListener("open", () => {
      this.reconnectDelay = RECONNECT_MIN;
      this.conn.dataset.state = "open";
      this.conn.title = t("conn.open");
      this.offline.hidden = true;
    });
    socket.addEventListener("message", (message) => this.receive(JSON.parse(String(message.data)) as Hello | KernelEvent));
    socket.addEventListener("close", () => {
      this.client = "";
      this.conn.dataset.state = "closed";
      this.conn.title = t("conn.closed");
      this.offline.hidden = false;
      window.setTimeout(() => this.connect(), this.reconnectDelay);
      this.reconnectDelay = Math.min(this.reconnectDelay * 2, RECONNECT_MAX);
    });
  }

  private send(message: ClientMessage): void {
    if (this.socket?.readyState === WebSocket.OPEN) this.socket.send(JSON.stringify(message));
  }

  private flushSave(): void {
    if (this.saveTimer) this.save();
  }

  private receive(message: Hello | KernelEvent): void {
    if (message.type === "hello") {
      this.hello(message);
      return;
    }
    switch (message.type) {
      case "notebook":
        if (message.notebook) {
          this.invalid = message.notebook.invalid ?? {};
          this.notebook(message.notebook);
        }
        // Counts applied saves; the E2E test waits on it.
        document.documentElement.dataset.revision = String(Number(document.documentElement.dataset.revision ?? 0) + 1);
        break;
      case "values":
        this.values = message.values ?? {};
        this.invalid = message.invalid ?? {};
        for (const cell of this.cells) cell.values(this.values);
        break;
      case "error":
        if (!message.cell) this.showError(message.error ?? t("error.generic"));
        else this.find(message.cell)?.event(message);
        break;
      default:
        if (message.cell) this.find(message.cell)?.event(message);
        if (message.type === "status" || message.type === "clear") this.scheduleOutline();
    }
  }

  private hello(hello: Hello): void {
    this.themes = hello.themes;
    this.themeSelect.replaceChildren(
      ...hello.themes.map((theme) => Object.assign(document.createElement("option"), { value: theme.name, textContent: theme.name })),
    );
    this.defaultTheme = hello.theme;

    const name = hello.notebook.file.split("/").pop() ?? hello.notebook.file;
    this.file.textContent = name;
    this.file.title = hello.notebook.file;
    document.title = t("app.documentTitle", { file: name });
    this.showBash(hello.notebook.bash);
    // An empty selection keeps the tags that the kernel has, from SHERRY_TAGS.
    if (this.selected.size > 0) this.sendTags();

    this.locked = hello.play;
    if (this.locked) document.documentElement.dataset.locked = "";
    this.values = hello.notebook.values;
    this.invalid = hello.notebook.invalid ?? {};
    this.client = randomId("t");
    this.rev = hello.notebook.rev;
    this.base = lastShared(this.base, this.sent, hello.notebook.cells ?? []);
    this.merge(hello.notebook.cells ?? [], true);
    this.style = "";
    this.applyStyle();
    this.setPlay(this.locked || this.play);
  }

  // showBash warns in the corner when the bash has no associative arrays,
  // so cells get no ${CELL[name]}.
  private showBash(bash: BashInfo): void {
    const warning = bashWarning(bash);
    this.bashWarning.hidden = warning === "";
    this.bashWarning.title = warning;
  }

  private setPlay(play: boolean): void {
    if (this.locked && !play) return;
    if (play) this.flushSave();
    this.play = play;
    document.documentElement.dataset.mode = play ? "play" : "edit";
    this.modeButton.textContent = t(play ? "header.edit" : "header.play");
    for (const cell of this.cells) cell.setPlay(play);
  }

  // notebook applies a changed notebook. After a save of this tab it takes
  // the metadata, and the text in the editors stays as typed. Any other
  // change goes into the editors.
  private notebook(notebook: Snapshot): void {
    this.values = notebook.values;
    this.rev = notebook.rev;
    const views = notebook.cells ?? [];
    if (notebook.author !== this.client) {
      this.merge(views, false);
      this.applyStyle();
      return;
    }
    this.base = this.sent.shift() ?? this.base;
    const byId = new Map(views.map((view) => [view.id, view]));
    for (const cell of this.cells) {
      const view = byId.get(cell.id);
      if (view) cell.update(view, this.values);
    }
    this.renderDeps();
  }

  // merge puts the cells of the kernel into the editors and keeps the edits
  // that the kernel does not have; then it saves them. reconnected is set
  // for the cells of a new connection, which may come from a new kernel.
  private merge(views: CellView[], reconnected: boolean): void {
    const remote = views.map(({ id, marker, body }) => ({ id, marker, body }));
    const pairs = (reconnected ? pairByText : pairById)(this.base, remote);
    const merged = merge(this.base, this.cells.map((cell) => cell.local()), remote, pairs, () => randomId("n"));
    const viewById = new Map(views.map((view) => [view.id, view]));
    const cellById = new Map(this.cells.map((cell) => [cell.id, cell]));
    this.merging = true;
    this.cells = merged.flatMap((result) => {
      const view = result.remote === undefined ? undefined : viewById.get(result.remote);
      const old = result.local === undefined ? undefined : cellById.get(result.local);
      if (old) {
        cellById.delete(old.id);
        if (view) {
          old.update(view, this.values);
          if (reconnected) old.reset(view);
        }
        old.merge(result);
        old.values(this.values);
        return [old];
      }
      if (!view) return [];
      const cell = new Cell(view, this, this.values);
      cell.setPlay(this.play);
      return [cell];
    });
    this.merging = false;
    for (const gone of cellById.values()) {
      gone.root.remove();
      gone.dispose();
    }
    this.base = remote;
    this.sent = [];
    this.renderOrder();
    if (!this.locked && !sameNotebook(this.cells.map((cell) => cell.saved()), remote)) this.save();
  }

  // renderOrder shows the cells in order. Moving the nodes drops the focus,
  // so it is set again.
  private renderOrder(): void {
    const roots = this.cells.map((cell) => cell.root);
    if (roots.length !== this.list.children.length || roots.some((root, i) => root !== this.list.children[i])) {
      const active = document.activeElement;
      const cell = this.cells.find((c) => c.root.contains(active));
      this.list.replaceChildren(...roots);
      if (cell?.inEditor(active)) cell.focus();
      else if (cell && active instanceof HTMLElement) active.focus();
    }
    this.renderDeps();
  }

  // renderDeps refreshes the dependency chips and the outline.
  private renderDeps(): void {
    this.scheduleOutline();
    this.renderFilter();
    const known = new Set<string>();
    const funcs = new Set<string>();
    for (const cell of this.cells) {
      for (const widget of cell.view.widgets ?? []) known.add(widget.name);
    }
    for (const cell of this.cells) {
      cell.deps(known, funcs);
      const produced = cell.producers();
      for (const name of produced.vars) known.add(name);
      for (const name of produced.funcs) funcs.add(name);
    }
  }

  // renderFilter draws a toggle per tag and hides the cells that the
  // selection leaves out. Selected tags that no cell has stay listed, so a
  // link keeps working while the notebook changes.
  private renderFilter(): void {
    const tags = allTags([...this.cells.map((cell) => cell.tags), [...this.selected]]);
    this.tagFilter.hidden = tags.length === 0;
    this.tagFilter.replaceChildren(
      ...tags.map((tag) => {
        const node = Object.assign(document.createElement("button"), { type: "button", className: "btn tag-toggle", textContent: tag });
        node.setAttribute("aria-pressed", String(this.selected.has(tag)));
        node.title = t("tags.only", { tag });
        node.addEventListener("click", () => this.toggleTag(tag));
        return node;
      }),
    );
    for (const cell of this.cells) cell.setFiltered(!shown(cell.tags, this.selected));
  }

  private toggleTag(tag: string): void {
    if (!this.selected.delete(tag)) this.selected.add(tag);
    history.replaceState(null, "", location.pathname + location.search + formatHash(location.hash, this.selected));
    this.renderFilter();
    this.sendTags();
  }

  // sendTags gives the kernel the selected tags, which hide the cells that
  // the selection leaves out.
  private sendTags(): void {
    this.send({ type: "tags", tags: [...this.selected] });
  }

  // scheduleOutline rebuilds the outline once per frame.
  private scheduleOutline(): void {
    if (this.outlineFrame) return;
    this.outlineFrame = window.requestAnimationFrame(() => {
      this.outlineFrame = 0;
      this.renderOutline();
    });
  }

  private renderOutline(): void {
    this.headings = [...this.list.querySelectorAll<HTMLElement>(HEADINGS)];
    const top = this.cells[0]?.source();
    const preamble = top && top.marker === "" ? top.body : "";
    const headings = this.headings.map((node) => ({ level: Number(node.tagName.slice(1)), text: node.textContent ?? "" }));
    const title = fileTitle(preamble);
    this.titled = title !== undefined;
    this.outline.render(outlineEntries(title, headings), this.titled);
    this.scheduleSpy();
  }

  // startSettings wires the gear menu. Debug shows what cells read and set.
  // Show hidden keeps cells whose condition failed or has not run.
  private startSettings(): void {
    const button = document.getElementById("settings") as HTMLButtonElement;
    const menu = document.getElementById("settings-menu") as HTMLElement;
    const open = (on: boolean): void => {
      menu.hidden = !on;
      button.setAttribute("aria-expanded", String(on));
    };
    button.addEventListener("click", () => open(menu.hidden));
    document.addEventListener("click", (event) => {
      if (!menu.hidden && !(event.target as Element | null)?.closest(".settings")) open(false);
    });
    settingToggle("debug", "data-debug", DEBUG_KEY);
    settingToggle("show-hidden", "data-show-hidden", SHOW_HIDDEN_KEY);
  }

  private showOutline(open: boolean, remember: boolean): void {
    document.body.classList.toggle("outline-open", open);
    this.outlineToggle.setAttribute("aria-expanded", String(open));
    if (remember) storageSet(OUTLINE_KEY, open ? "1" : "0");
  }

  // jump scrolls to the top for the title entry, else to the heading.
  private jump(index: number): void {
    const target = this.headings[this.titled ? index - 1 : index];
    if (target) target.scrollIntoView({ behavior: "smooth", block: "start" });
    else window.scrollTo({ top: 0, behavior: "smooth" });
    // The overlay outline on narrow screens would cover the heading.
    if (window.innerWidth < OUTLINE_MIN_WIDTH) this.showOutline(false, false);
  }

  // scheduleSpy marks the entry of the last heading above the header line, once per frame.
  private scheduleSpy(): void {
    if (this.spyFrame) return;
    this.spyFrame = window.requestAnimationFrame(() => {
      this.spyFrame = 0;
      const line = this.header.offsetHeight + SPY_SLACK;
      const heads = this.headings.map((node) => node.getBoundingClientRect().top);
      const tops = this.titled ? [-Infinity, ...heads] : heads;
      this.outline.setActive(activeIndex(tops, line));
    });
  }

  // preamble returns the cell that holds the text above the first marker.
  private preamble(): Cell | undefined {
    const top = this.cells[0];
    return top?.source().marker === "" ? top : undefined;
  }

  // applyStyle applies the style line of the document when it changed. A
  // theme in the document wins over the browser choice and `--theme`.
  private applyStyle(): void {
    const style = parseStyle(this.preamble()?.source().body ?? "");
    const key = JSON.stringify(style);
    if (key === this.style) return;
    this.style = key;
    applyFonts(style, this.baseFonts);
    for (const cell of this.cells) cell.setFont();
    this.colors = style.colors;
    this.pickTheme(style.theme ?? storageGet(THEME_KEY) ?? this.defaultTheme, false);
  }

  // chooseTheme handles the theme selector. While the document can be
  // saved, the theme goes into its style line; else the browser keeps it.
  private chooseTheme(name: string): void {
    if (this.locked) {
      this.pickTheme(name, true);
      return;
    }
    const cell = this.preamble() ?? this.insert(0, "", "", false);
    const body = cell.source().body;
    cell.setBody(withStyle(body, { ...parseStyle(body), theme: name }));
    this.save();
  }

  private pickTheme(name: string, remember: boolean): void {
    const base = this.themes.find((t) => t.name === name) ?? this.themes[0];
    if (!base) return;
    const theme = withColors(base, this.colors);
    this.current = theme;
    this.themeSelect.value = theme.name;
    applyTheme(theme);
    for (const cell of this.cells) cell.setTheme(theme);
    if (remember) storageSet(THEME_KEY, theme.name);
  }

  private find(id: string): Cell | undefined {
    return this.cells.find((cell) => cell.id === id);
  }

  private showError(text: string): void {
    this.errorBar.textContent = text;
    this.errorBar.hidden = false;
    window.setTimeout(() => (this.errorBar.hidden = true), 6000);
  }
}

// The browser picks the language; the page starts in English.
setLocale(pickLocale(navigator.languages, Object.keys(LOCALES)));
document.documentElement.lang = locale();
translateDocument(document);
new App().start();

// settingToggle binds a gear menu checkbox to an attribute on the root
// element and keeps the choice in storage.
function settingToggle(id: string, attribute: string, key: string): void {
  const input = document.getElementById(id) as HTMLInputElement;
  const apply = (): void => {
    document.documentElement.toggleAttribute(attribute, input.checked);
  };
  input.checked = storageGet(key) === "1";
  apply();
  input.addEventListener("change", () => {
    apply();
    storageSet(key, input.checked ? "1" : "0");
  });
}
