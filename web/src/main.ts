import "@xterm/xterm/css/xterm.css";
import "./style.css";
import { Cell, type CellHost } from "./cell.ts";
import { encodeBase64, type CellView, type ClientMessage, type Hello, type KernelEvent, type Size, type Theme } from "./protocol.ts";

// Delay between the last edit and the save.
const SAVE_DELAY = 600;
// Reconnect backoff bounds.
const RECONNECT_MIN = 250;
const RECONNECT_MAX = 5000;
const THEME_KEY = "sherry.theme";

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

function applyTheme(theme: Theme): void {
  const root = document.documentElement;
  for (const [key, value] of Object.entries(theme.ui)) root.style.setProperty(`--${key}`, value);
  for (const [key, value] of Object.entries(theme.terminal)) root.style.setProperty(`--term-${key}`, value);
  root.style.colorScheme = theme.dark ? "dark" : "light";
}

class App implements CellHost {
  private socket: WebSocket | null = null;
  private cells: Cell[] = [];
  private values: Record<string, string> = {};
  private themes: Theme[] = [];
  private current: Theme | undefined;
  private saveTimer = 0;
  private reconnectDelay = RECONNECT_MIN;
  private readonly list = document.getElementById("cells") as HTMLElement;
  private readonly file = document.getElementById("file") as HTMLElement;
  private readonly saved = document.getElementById("saved") as HTMLElement;
  private readonly conn = document.getElementById("conn") as HTMLElement;
  private readonly themeSelect = document.getElementById("theme") as HTMLSelectElement;
  private readonly errorBar = document.getElementById("error") as HTMLElement;

  start(): void {
    document.getElementById("run-all")?.addEventListener("click", () => this.send({ type: "runAll" }));
    document.getElementById("add")?.addEventListener("click", () => this.addAfter(this.cells[this.cells.length - 1]));
    this.themeSelect.addEventListener("change", () => this.pickTheme(this.themeSelect.value, true));
    window.addEventListener("keydown", (event) => {
      if ((event.metaKey || event.ctrlKey) && event.key === "s") {
        event.preventDefault();
        this.save();
      }
    });
    window.addEventListener("beforeunload", () => this.flushSave());
    this.connect();
  }

  // CellHost

  changed(): void {
    this.saved.textContent = "editing";
    clearTimeout(this.saveTimer);
    this.saveTimer = window.setTimeout(() => this.save(), SAVE_DELAY);
  }

  save(): void {
    clearTimeout(this.saveTimer);
    this.saveTimer = 0;
    this.send({ type: "save", cells: this.cells.map((cell) => cell.source()) });
    this.saved.textContent = "saved";
  }

  run(cell: Cell): void {
    this.flushSave();
    const size = cell.view.header.kind === "pty" ? cell.terminalSize() : undefined;
    this.send({ type: "run", cell: cell.id, size });
  }

  stop(cell: Cell): void {
    this.send({ type: "stop", cell: cell.id });
  }

  remove(cell: Cell): void {
    this.cells = this.cells.filter((c) => c !== cell);
    cell.root.remove();
    cell.dispose();
    this.save();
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
    const id = `n${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    const view: CellView = {
      id,
      marker: `# %% cell: cell${this.cells.length + 1}\n`,
      body: "",
      header: { kind: "cell", name: "", attrs: {} },
      widgets: [],
      analysis: { inputs: [], assigns: [], functions: [], calls: [], statements: 0 },
      status: "idle",
      outputs: [],
      log: [],
    };
    const cell = new Cell(view, this, this.values);
    const index = after ? this.cells.indexOf(after) + 1 : this.cells.length;
    this.cells.splice(index, 0, cell);
    this.renderOrder();
    cell.focus();
    this.save();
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
      this.conn.title = "connected";
    });
    socket.addEventListener("message", (message) => this.receive(JSON.parse(String(message.data)) as Hello | KernelEvent));
    socket.addEventListener("close", () => {
      this.conn.dataset.state = "closed";
      this.conn.title = "disconnected, reconnecting";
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
        if (message.notebook) this.notebook(message.notebook.cells, message.notebook.values);
        // Counts applied saves; the E2E test waits on it.
        document.documentElement.dataset.revision = String(Number(document.documentElement.dataset.revision ?? 0) + 1);
        break;
      case "values":
        this.values = message.values ?? {};
        for (const cell of this.cells) cell.values(this.values);
        break;
      case "error":
        if (!message.cell) this.showError(message.error ?? "error");
        else this.find(message.cell)?.event(message);
        break;
      default:
        if (message.cell) this.find(message.cell)?.event(message);
        if (message.type === "status") this.renderDeps();
    }
  }

  private hello(hello: Hello): void {
    this.themes = hello.themes;
    this.themeSelect.replaceChildren(
      ...hello.themes.map((theme) => Object.assign(document.createElement("option"), { value: theme.name, textContent: theme.name })),
    );
    this.pickTheme(storageGet(THEME_KEY) ?? hello.theme, false);

    const name = hello.notebook.file.split("/").pop() ?? hello.notebook.file;
    this.file.textContent = name;
    this.file.title = hello.notebook.file;
    document.title = `${name} · sherry`;

    for (const cell of this.cells) cell.dispose();
    this.values = hello.notebook.values;
    this.cells = hello.notebook.cells.map((view) => new Cell(view, this, this.values));
    this.renderOrder();
    this.saved.textContent = "saved";
  }

  // notebook applies a saved notebook: metadata for known cells, while the
  // text in the editors stays as typed.
  private notebook(views: CellView[], values: Record<string, string>): void {
    this.values = values;
    const byId = new Map(views.map((view) => [view.id, view]));
    for (const cell of this.cells) {
      const view = byId.get(cell.id);
      if (view) cell.update(view, values);
    }
    this.renderDeps();
  }

  private renderOrder(): void {
    this.list.replaceChildren(...this.cells.map((cell) => cell.root));
    this.renderDeps();
  }

  private renderDeps(): void {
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

  private pickTheme(name: string, remember: boolean): void {
    const theme = this.themes.find((t) => t.name === name) ?? this.themes[0];
    if (!theme) return;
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

new App().start();
