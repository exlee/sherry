// End-to-end test of the editor in headless Chrome, driven over CDP.
//
// Opens the widgets and ui tutorials in headless Chrome. Checks that the
// cells run, that a slider change reruns the cells downstream, that a save
// does not rebuild widgets (no flicker) and that `sherry ui` forms render.
// Saves screenshots to e2e/out.
//
// Usage: node e2e/editor.mjs [SHERRY_BIN]   (CHROME=path overrides the browser)
import { spawn } from "node:child_process";
import { existsSync, lstatSync, mkdtempSync, readFileSync, symlinkSync, watch, writeFileSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const TIMEOUT = 15000;
const sherryBin = resolve(process.argv[2] ?? "sherry");
const chromes = [
  process.env.CHROME,
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/Applications/Google Chrome.app/Contents/MacOS/Chromium",
  "/Applications/Chromium.app/Contents/MacOS/Chromium",
  "/usr/bin/chromium",
  "/usr/bin/google-chrome",
].filter(Boolean);
const chrome = chromes.find((path) => existsSync(path));
if (!chrome) throw new Error("no Chrome found; set CHROME");

const dir = mkdtempSync(join(tmpdir(), "sherry-e2e-"));
const children = [];
const step = (text) => console.log(`e2e: ${text}`);

function start(cmd, args, pattern, stream) {
  const child = spawn(cmd, args, { stdio: ["ignore", "pipe", "pipe"] });
  children.push(child);
  return new Promise((ok, fail) => {
    const timer = setTimeout(() => fail(new Error(`${cmd}: no ${pattern} in output`)), TIMEOUT);
    let seen = "";
    child[stream].on("data", (chunk) => {
      seen += chunk;
      const match = seen.match(pattern);
      if (match) {
        clearTimeout(timer);
        ok(match[0]);
      }
    });
    child.on("exit", (code) => fail(new Error(`${cmd} exited ${code}: ${seen}`)));
  });
}

class CDP {
  constructor(url) {
    this.ws = new WebSocket(url);
    this.next = 1;
    this.pending = new Map();
    this.listeners = new Map();
    this.ws.addEventListener("message", (event) => {
      const msg = JSON.parse(event.data);
      if (msg.method) {
        const listener = this.listeners.get(msg.method);
        this.listeners.delete(msg.method);
        listener?.(msg.params);
        return;
      }
      const waiter = this.pending.get(msg.id);
      if (!waiter) return;
      this.pending.delete(msg.id);
      msg.error ? waiter.fail(new Error(JSON.stringify(msg.error))) : waiter.ok(msg.result);
    });
  }
  open() {
    return new Promise((ok) => this.ws.addEventListener("open", ok, { once: true }));
  }
  // once resolves on the next event named method.
  once(method) {
    return new Promise((ok) => this.listeners.set(method, ok));
  }
  send(method, params = {}, sessionId) {
    const id = this.next++;
    this.ws.send(JSON.stringify({ id, method, params, sessionId }));
    return new Promise((ok, fail) => this.pending.set(id, { ok, fail }));
  }
}

// waitFor resolves when expr is true in the page. A MutationObserver checks
// after every DOM change; there is no polling.
async function waitFor(cdp, session, expr, what) {
  const source = `new Promise((ok, fail) => {
    const check = () => { try { if (${expr}) { observer.disconnect(); clearTimeout(timer); ok(true); } } catch {} };
    const observer = new MutationObserver(check);
    const timer = setTimeout(() => { observer.disconnect(); fail(new Error("timeout")); }, ${TIMEOUT});
    observer.observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
    check();
  })`;
  const result = await cdp.send("Runtime.evaluate", { expression: source, awaitPromise: true }, session);
  if (result.exceptionDetails) throw new Error(`waiting for ${what}: ${result.exceptionDetails.exception?.description}`);
  step(`ok: ${what}`);
}

const text = (needle) => `document.body.innerText.includes(${JSON.stringify(needle)})`;
// cellBy finds a cell by name under a current (### NAME:) or old (# %% cell: NAME) marker.
const cellBy = (name) =>
  `[...document.querySelectorAll(".cell")].find((c) => /^(### (\\w+ )?|# %% cell:? )'?${name}'?(:|\\s|$)/.test(c.querySelector(".marker").value))`;

try {
  const tutorial = (topic) =>
    start(sherryBin, ["tutorial", topic, "--no-open", "--out", join(dir, `${topic}.sh`)], /http:\/\/\S+/, "stdout");
  const url = await tutorial("widgets");
  const uiURL = await tutorial("ui");
  step(`sherry at ${url} and ${uiURL}`);

  const browserWS = await start(
    chrome,
    ["--headless=new", "--disable-gpu", "--no-first-run", `--user-data-dir=${join(dir, "profile")}`, "--remote-debugging-port=0", "--window-size=1200,1800"],
    /ws:\/\/\S+/,
    "stderr",
  );
  const cdp = new CDP(browserWS);
  await cdp.open();
  const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
  await cdp.send("Page.enable", {}, sessionId);
  await cdp.send("Runtime.enable", {}, sessionId);
  // The token URL redirects; the load event fires for the editor page.
  const navigate = async (target) => {
    const loaded = cdp.once("Page.loadEventFired");
    await cdp.send("Page.navigate", { url: target }, sessionId);
    await loaded;
  };
  const screenshot = async (name) => {
    const shot = await cdp.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true }, sessionId);
    mkdirSync("e2e/out", { recursive: true });
    writeFileSync(`e2e/out/${name}.png`, Buffer.from(shot.data, "base64"));
    step(`screenshot e2e/out/${name}.png`);
  };

  await navigate(uiURL);
  await waitFor(cdp, sessionId, `document.querySelector('.ui-form form[action^="https://duckduckgo.com"]')`, "sherry ui form rendered");
  await waitFor(cdp, sessionId, `document.querySelector('a.ui-link') && document.querySelector('iframe.ui-html')`, "sherry ui link and html rendered");
  // The reads and sets chips are internal details: only Debug shows them.
  const depsShown = `[...document.querySelectorAll(".deps")].some((el) => el.offsetParent !== null)`;
  await waitFor(cdp, sessionId, `document.querySelector(".dep-list .chip") && !(${depsShown})`, "reads and sets chips hidden without debug");
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("settings").click(); document.getElementById("debug").click()` }, sessionId);
  await waitFor(cdp, sessionId, depsShown, "Debug in the gear menu shows the chips");
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("debug").click(); document.body.click()` }, sessionId);
  await waitFor(cdp, sessionId, `!(${depsShown}) && document.getElementById("settings-menu").hidden`, "Debug off hides the chips; an outside click closes the menu");
  await waitFor(
    cdp,
    sessionId,
    `!!(document.querySelector('.output-markdown h2 em') && document.querySelector('.output-json pre:not(.output-json-broken)')?.textContent.includes('\\n  ') && document.querySelector('.output-csv th'))`,
    "output modes rendered markdown, pretty JSON and a CSV table",
  );
  // The copy buttons put the pretty JSON and the plain text lines on the clipboard.
  await cdp.send(
    "Runtime.evaluate",
    {
      expression: `(() => {
        window.__copied = [];
        navigator.clipboard.writeText = async (text) => { window.__copied.push(text); };
        document.querySelector('.output-json > .copy-button').click();
        document.querySelector('.text-output > .copy-button').click();
      })()`,
    },
    sessionId,
  );
  await waitFor(
    cdp,
    sessionId,
    `(() => {
      const [json, text] = window.__copied;
      const out = document.querySelector('.text-output:has(> .copy-button)');
      return json === document.querySelector('.output-json pre').textContent &&
        text === [...out.querySelectorAll(':scope > .line')].map((l) => l.textContent).join('\\n');
    })()`,
    "copy buttons copied the JSON and the text output",
  );
  // The outline is the file title, then the headings of the markdown output.
  await waitFor(
    cdp,
    sessionId,
    `(() => {
      const entries = [...document.querySelectorAll("#outline .outline-entry")];
      const headings = [...document.querySelectorAll(".output-markdown :is(h1, h2, h3, h4, h5, h6)")];
      return headings.length > 0 && entries.length === headings.length + 1
        && entries[0].classList.contains("outline-title") && entries[0].classList.contains("active")
        && headings.every((h, i) => entries[i + 1].textContent === h.textContent.trim());
    })()`,
    "outline lists the title and the markdown headings",
  );
  await screenshot("ui");

  await navigate(url);
  await waitFor(cdp, sessionId, text("COUNT=5 SCALE=1.5 NAME=sherry COLOR=green LOUD=false"), "first cell ran with widget defaults");
  await waitFor(cdp, sessionId, text("total: 7.5"), "outputs flowed through two cells");
  // Widget attributes read variables of earlier cells.
  await waitFor(cdp, sessionId, text("result: 1 x apple"), "select options and default came from FRUITS");
  await waitFor(
    cdp,
    sessionId,
    `[...document.querySelectorAll(".widget-option select")].some((s) => [...s.options].filter((o) => o.value !== "").map((o) => o.value).join() === "apple,pear,plum")`,
    "select shows the expanded options",
  );
  // validate= rejects a value and shows its output. A valid value reruns
  // the cell; the old output stays until the new output replaces it.
  const amount = `[...document.querySelectorAll(".widget-text")].find((l) => l.querySelector(".widget-label").textContent === "Amount")`;
  const typeAmount = (value) =>
    cdp.send(
      "Runtime.evaluate",
      { expression: `(() => { const i = ${amount}.querySelector("input"); i.value = ${JSON.stringify(value)}; i.dispatchEvent(new Event("change", { bubbles: true })); })()` },
      sessionId,
    );
  await cdp.send(
    "Runtime.evaluate",
    {
      expression: `(() => {
        const out = ${cellBy("pick")}.querySelector(".text-output");
        window.__gaps = 0;
        new MutationObserver(() => { if (!out.textContent.includes("result: ")) window.__gaps++; }).observe(out, { subtree: true, childList: true, characterData: true });
      })()`,
    },
    sessionId,
  );
  await typeAmount("1x");
  await waitFor(cdp, sessionId, `${amount}.closest(".widget-box").querySelector(".widget-error").textContent.includes("1x")`, "validate showed its output under the widget");
  await typeAmount("12");
  await waitFor(cdp, sessionId, text("result: 12 x apple"), "a valid value reran the cell");
  await waitFor(cdp, sessionId, `${amount}.closest(".widget-box").querySelector(".widget-error").textContent === ""`, "the error line cleared");
  await waitFor(cdp, sessionId, "window.__gaps === 0", "the rerun never showed the cell without output");
  // Toggle, radio and multiselect send their values; options show labels.
  await waitFor(cdp, sessionId, text("size=m toppings=cheese,olive bold=true"), "choice widgets ran with their defaults");
  const widgetBy = (label) => `[...document.querySelectorAll(".widget")].find((w) => w.querySelector(".widget-label").textContent === ${JSON.stringify(label)})`;
  await cdp.send("Runtime.evaluate", { expression: `${widgetBy("Bold")}.querySelector("button.toggle").click()` }, sessionId);
  await waitFor(cdp, sessionId, `${text("bold=false")} && ${widgetBy("Bold")}.querySelector(".toggle-state").textContent === "off"`, "the toggle switched off");
  await cdp.send("Runtime.evaluate", { expression: `[...${widgetBy("SIZE")}.querySelectorAll(".choice")].find((c) => c.textContent === "Large").querySelector("input").click()` }, sessionId);
  await waitFor(cdp, sessionId, text("size=l toppings=cheese,olive"), "a radio label picked its value");
  await cdp.send(
    "Runtime.evaluate",
    {
      expression: `(() => { const s = ${widgetBy("Toppings")}.querySelector("input[type=search]"); s.value = "PEP"; s.dispatchEvent(new Event("input", { bubbles: true })); })()`,
    },
    sessionId,
  );
  await waitFor(
    cdp,
    sessionId,
    `[...${widgetBy("Toppings")}.querySelectorAll(".choice")].filter((c) => !c.hidden).map((c) => c.textContent).join() === "Peppers"`,
    "search filtered the multiselect options",
  );
  await cdp.send("Runtime.evaluate", { expression: `[...${widgetBy("Toppings")}.querySelectorAll(".choice")].find((c) => !c.hidden).querySelector("input").click()` }, sessionId);
  await waitFor(cdp, sessionId, text("toppings=cheese,olive,pepper"), "a multiselect pick joined the values in option order");
  await screenshot("choices");

  await cdp.send("Runtime.evaluate", {
    expression: `(() => { const s = document.querySelector('input[type=range]'); s.value = "3"; s.dispatchEvent(new Event("input", { bubbles: true })); })()`,
  }, sessionId);
  await waitFor(cdp, sessionId, text("total: 4.5"), "slider change reran the chain of dependent cells");

  // A click focuses the editor. Focus must not change the gutter color or
  // move anything in the cell.
  const look = `(() => {
    const cell = document.querySelector(".cell");
    const box = (el) => { const r = el.getBoundingClientRect(); return [r.x, r.y, r.width, r.height]; };
    const gutter = cell.querySelector(".cm-gutters");
    const line = cell.querySelector(".cm-line");
    return JSON.stringify({
      gutterBackground: getComputedStyle(gutter).backgroundColor,
      gutterBorder: getComputedStyle(gutter).borderRightColor,
      gutter: box(gutter), line: box(line), editor: box(cell.querySelector(".cm-editor")), cell: box(cell),
    });
  })()`;
  const before = JSON.parse((await cdp.send("Runtime.evaluate", { expression: look }, sessionId)).result.value);
  const [x, y] = before.line;
  for (const type of ["mousePressed", "mouseReleased"]) {
    await cdp.send("Input.dispatchMouseEvent", { type, x: x + 40, y: y + 4, button: "left", clickCount: 1 }, sessionId);
  }
  await waitFor(cdp, sessionId, `document.querySelector(".cell .cm-editor.cm-focused")`, "click focused the editor");
  const after = JSON.parse((await cdp.send("Runtime.evaluate", { expression: look }, sessionId)).result.value);
  const changed = Object.keys(before).filter((key) => JSON.stringify(before[key]) !== JSON.stringify(after[key]));
  if (changed.length > 0) {
    throw new Error(`focus changed ${changed.map((key) => `${key}: ${JSON.stringify(before[key])} -> ${JSON.stringify(after[key])}`).join("; ")}`);
  }
  step("ok: focus kept gutter color and layout");

  // Typing saves the notebook and the server sends it back. The widgets and
  // chips must stay the same DOM nodes, or the page flickers.
  await cdp.send("Runtime.evaluate", {
    expression: `(() => {
      window.__slider = document.querySelector(".widgets input[type=range]");
      window.__chip = document.querySelector(".dep-list .chip");
      window.__rev = Number(document.documentElement.dataset.revision ?? 0);
      const cell = [...document.querySelectorAll(".cell")].find((c) => c.querySelector(".marker").value.includes("inputs"));
      cell.querySelector(".cm-content").focus();
    })()`,
  }, sessionId);
  await cdp.send("Input.insertText", { text: "# typed\n" }, sessionId);
  await waitFor(cdp, sessionId, "Number(document.documentElement.dataset.revision ?? 0) > window.__rev", "edit was saved and echoed");
  const kept = await cdp.send("Runtime.evaluate", { expression: "window.__slider.isConnected && window.__chip.isConnected" }, sessionId);
  if (kept.result.value !== true) throw new Error("save echo rebuilt widgets or chips (flicker)");
  step("ok: save echo kept widget and chip nodes");

  await screenshot("widgets");

  // Marimo shortcuts. Mod is Cmd on macOS, Ctrl elsewhere.
  const mac = (await cdp.send("Runtime.evaluate", { expression: "/Mac/.test(navigator.platform)" }, sessionId)).result.value;
  const MOD = mac ? 4 : 2;
  const SHIFT = 8;
  const press = async (key, code, modifiers = 0) => {
    for (const type of ["rawKeyDown", "keyUp"]) {
      await cdp.send("Input.dispatchKeyEvent", { type, key, code, modifiers }, sessionId);
    }
  };
  const count = async () => (await cdp.send("Runtime.evaluate", { expression: "document.querySelectorAll('.cell').length" }, sessionId)).result.value;
  const cells = await count();
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector(".cell .cm-content").focus()` }, sessionId);
  await press("P", "KeyP", MOD | SHIFT);
  await waitFor(cdp, sessionId, `document.querySelectorAll(".cell").length === ${cells + 1} && document.activeElement.closest(".cell") === document.querySelectorAll(".cell")[1]`, "Mod-Shift-p added a cell below and focused it");
  await press("Escape", "Escape");
  await waitFor(cdp, sessionId, `document.activeElement === document.querySelectorAll(".cell")[1]`, "Escape entered command mode");
  await press("x", "KeyX");
  await waitFor(cdp, sessionId, `document.querySelectorAll(".cell").length === ${cells}`, "x cut the cell");
  await press("v", "KeyV");
  await waitFor(cdp, sessionId, `document.querySelectorAll(".cell").length === ${cells + 1}`, "v pasted the cell");
  await press("Backspace", "Backspace", SHIFT);
  await waitFor(cdp, sessionId, `document.querySelectorAll(".cell").length === ${cells}`, "Shift-Backspace deleted the cell in command mode");
  await press("H", "KeyH", MOD | SHIFT);
  await waitFor(cdp, sessionId, `document.getElementById("help").open && document.querySelectorAll("#help kbd").length > 0`, "Mod-Shift-h opened the shortcut help");
  await screenshot("shortcuts");

  // Play mode hides the code and the cell heads, and keeps widgets and outputs visible.
  const shown = (selector) => `[...document.querySelectorAll(${JSON.stringify(selector)})].some((el) => el.offsetParent !== null)`;
  const playView = `!${shown(".cm-editor")} && !${shown(".cell-head")} && ${shown(".widgets input")} && ${shown(".text-output")}`;
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("mode").click()` }, sessionId);
  await waitFor(cdp, sessionId, playView, "edit page toggled to play: code hidden, widgets and outputs shown");
  await screenshot("play");
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("mode").click()` }, sessionId);
  await waitFor(cdp, sessionId, shown(".cm-editor"), "edit page toggled back to edit");

  // Tags and conditions: a role widget hides cells in play mode, and the
  // tag filter hides tagged cells and keeps the selection in the URL.
  const audienceURL = await tutorial("audience");
  await navigate(audienceURL);
  const statusOf = (name, status) => `${cellBy(name)}?.dataset.status === ${JSON.stringify(status)}`;
  const visible = (name) => `${cellBy(name)}?.offsetParent !== null`;
  await waitFor(cdp, sessionId, `${statusOf("cluster", "done")} && ${statusOf("vendor", "done")} && ${statusOf("env-only", "hidden")}`, "conditions ran: role cells done, env-only hidden");
  await waitFor(cdp, sessionId, `!${visible("env-only")} && ${visible("cluster")}`, "edit mode drops the hidden cell");
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("mode").click()` }, sessionId);
  await waitFor(cdp, sessionId, `!${visible("env-only")} && ${visible("cluster")}`, "play mode drops the hidden cell");
await cdp.send("Runtime.evaluate", { expression: `document.getElementById("settings").click(); document.getElementById("show-hidden").click()` }, sessionId);
await waitFor(cdp, sessionId, visible("env-only"), "Show hidden in the gear menu keeps the hidden cell in play mode");
await cdp.send("Runtime.evaluate", { expression: `document.getElementById("show-hidden").click(); document.body.click()` }, sessionId);
await waitFor(cdp, sessionId, `!${visible("env-only")} && document.getElementById("settings-menu").hidden`, "Show hidden off drops the hidden cell again");
  await cdp.send("Runtime.evaluate", {
    expression: `(() => { const s = document.querySelector('.widgets select'); s.value = "vendor-admin"; s.dispatchEvent(new Event("change", { bubbles: true })); s.dispatchEvent(new Event("input", { bubbles: true })); })()`,
  }, sessionId);
  await waitFor(cdp, sessionId, `${statusOf("cluster", "hidden")} && !${visible("cluster")} && ${visible("vendor")}`, "role change hid the devops cell");
  await waitFor(cdp, sessionId, text("NAMESPACE=unset"), "the hidden cell passed no outputs on");
  await cdp.send("Runtime.evaluate", { expression: `[...document.querySelectorAll("#tag-filter button")].find((b) => b.textContent === "devops").click()` }, sessionId);
  await waitFor(cdp, sessionId, `!${visible("vendor")} && ${visible("done")} && new URLSearchParams(location.hash.slice(1)).get("tags") === "devops"`, "tag filter hid other tags, kept untagged cells, set the URL");
  await screenshot("audience");

  const playURL = await start(sherryBin, ["play", "--no-open", "--run", join(dir, "widgets.sh")], /http:\/\/\S+/, "stdout");
  await navigate(playURL);
  await waitFor(cdp, sessionId, `${playView} && !${shown("#mode")}`, "sherry play: code hidden, no edit toggle");

  // sherry play runs every cell on start. A widget without a default leaves
  // its readers waiting; cells without widgets and output stay hidden.
  const waitingPath = join(dir, "waiting.sh");
  writeFileSync(
    waitingPath,
    ["# %% cell: setvar", "A=123", "# %% cell: ask", "# @text WHO", 'echo "asked $WHO"', "# %% cell: show", 'echo "hello $WHO from $A"', "# %% cell: free", "echo free-ran", ""].join("\n"),
  );
  const playStatus = (name, status) => `${cellBy(name)}?.dataset.status === ${JSON.stringify(status)}`;
  const playVisible = (name) => `${cellBy(name)}?.offsetParent !== null`;
  const waitingURL = await start(sherryBin, ["play", "--no-open", waitingPath], /http:\/\/\S+/, "stdout");
  await navigate(waitingURL);
  await waitFor(
    cdp,
    sessionId,
    `${playStatus("setvar", "done")} && ${playStatus("ask", "waiting")} && ${playStatus("show", "waiting")} && ${text("free-ran")}`,
    "sherry play ran every cell; readers of the unset widget wait",
  );
  await waitFor(cdp, sessionId, `!${playVisible("setvar")} && !${playVisible("show")} && ${playVisible("ask")}`, "anonymous cells hidden, the waiting widget cell shown");
  await screenshot("play-waiting");
  await cdp.send("Runtime.evaluate", {
    expression: `(() => { const i = ${cellBy("ask")}.querySelector(".widgets input"); i.value = "world"; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); })()`,
  }, sessionId);
  await waitFor(cdp, sessionId, `${text("hello world from 123")} && ${playVisible("show")}`, "submitting the widget ran the waiting cells");

  // Edits survive a stopped sherry, a second editor and a second notebook.
  const realPath = join(dir, "real.sh");
  const linkPath = join(dir, "link.sh");
  writeFileSync(realPath, ["### one:", 'echo "args:$#:$1:$2"', "", "### two:", "echo two", "", "### three:", "echo three", ""].join("\n"));
  symlinkSync("real.sh", linkPath);
  // fileHas resolves when the file passes check; it looks after every write.
  const fileHas = (check, what) =>
    new Promise((ok, fail) => {
      const look = () => {
        if (!check(readFileSync(realPath, "utf8"))) return;
        clearTimeout(timer);
        watcher.close();
        step(`ok: ${what}`);
        ok();
      };
      const watcher = watch(dir, look);
      const timer = setTimeout(() => {
        watcher.close();
        fail(new Error(`waiting for ${what}: ${readFileSync(realPath, "utf8")}`));
      }, TIMEOUT);
      look();
    });
  const startLink = () => start(sherryBin, ["edit", "--no-open", "--run", linkPath, "first arg", "-x"], /http:\/\/\S+/, "stdout");
  const linkURL = await startLink();
  const linkSherry = children.at(-1);
  await navigate(linkURL);
  await waitFor(cdp, sessionId, text("args:2:first arg:-x"), "the cell got the script arguments");

  const otherPath = join(dir, "other.sh");
  const otherURL = await start(sherryBin, ["edit", "--no-open", otherPath], /http:\/\/\S+/, "stdout");
  await navigate(otherURL);
  await waitFor(cdp, sessionId, `document.querySelectorAll(".cell").length > 0`, "a second notebook opened");
  await navigate(new URL("/", linkURL).href);
  await waitFor(cdp, sessionId, `!!${cellBy("one")}`, "the first notebook reloaded without its token URL");

  const content = (name) => `${cellBy(name)}.querySelector(".cm-content")`;
  // typeAtEnd types at the end of the body, as a person does.
  const typeAtEnd = async (name, typed) => {
    await cdp.send("Runtime.evaluate", { expression: `${content(name)}.focus()` }, sessionId);
    await cdp.send("Input.dispatchKeyEvent", { type: "rawKeyDown", key: "End", code: "End", windowsVirtualKeyCode: 35, modifiers: 2, commands: ["moveToEndOfDocument"] }, sessionId);
    await cdp.send("Input.insertText", { text: typed }, sessionId);
  };
  const onDisk = (from, to) => writeFileSync(realPath, readFileSync(realPath, "utf8").replace(from, to));

  onDisk("echo two", "echo two-from-vim");
  await waitFor(cdp, sessionId, `${content("two")}.textContent.includes("two-from-vim")`, "a change in the file reached the open editor");
  await typeAtEnd("three", "echo typed-online\n");
  await fileHas((src) => src.includes("typed-online") && src.includes("two-from-vim"), "the next save kept the change from the other editor");

  // Both sides change one cell: the file keeps its version until a choice.
  await typeAtEnd("two", "echo mine\n");
  onDisk("echo two-from-vim", "echo two-again");
  const conflict = `${cellBy("two")}.querySelector(".cell-conflict")`;
  await waitFor(cdp, sessionId, `!${conflict}.hidden && ${conflict}.querySelector("pre").textContent.includes("two-again") && ${content("two")}.textContent.includes("echo mine")`, "a cell changed on both sides shows both versions");
  await screenshot("conflict");
  if (readFileSync(realPath, "utf8").includes("echo mine")) throw new Error("the conflict overwrote the file");
  await cdp.send("Runtime.evaluate", { expression: `${conflict}.querySelector("button").click()` }, sessionId);
  await fileHas((src) => src.includes("echo mine") && !src.includes("two-again") && src.includes("typed-online"), "Keep mine saved the version of the tab");

  linkSherry.kill();
  await waitFor(cdp, sessionId, `!document.getElementById("offline").hidden`, "the page noticed the stopped sherry");
  await typeAtEnd("three", "echo typed-offline\n");
  onDisk('echo "args', 'echo "offline-args');
  await startLink();
  await fileHas((src) => src.includes("typed-offline") && src.includes("offline-args"), "the restarted sherry saved the offline edit next to the change in the file");
  await waitFor(
    cdp,
    sessionId,
    `${content("three")}.textContent.includes("typed-offline") && ${content("one")}.textContent.includes("offline-args") && document.activeElement === ${content("three")}`,
    "the editors show both edits and keep the focus",
  );

  await press("Escape", "Escape");
  await press("Backspace", "Backspace", SHIFT);
  await waitFor(cdp, sessionId, `!${cellBy("three")} && !document.getElementById("undo-delete").hidden`, "Shift-Backspace deleted the cell");
  await fileHas((src) => !src.includes("typed-offline"), "the delete was saved");
  await screenshot("undo-delete");
  await press("z", "KeyZ");
  await fileHas((src) => src.includes("typed-offline"), "z brought the cell back into the file");
  await waitFor(cdp, sessionId, `[...document.querySelectorAll(".cell")].indexOf(${cellBy("three")}) === 2 && document.getElementById("undo-delete").hidden`, "the cell is at its old position");
  await press("Backspace", "Backspace", SHIFT);
  await waitFor(cdp, sessionId, `!${cellBy("three")}`, "the cell was deleted again");
  await cdp.send("Runtime.evaluate", { expression: `document.getElementById("undo-delete").click()` }, sessionId);
  await waitFor(cdp, sessionId, `${content("three")}?.textContent.includes("typed-offline")`, "the Undo delete button brought the cell back");
  if (!lstatSync(linkPath).isSymbolicLink()) throw new Error("a save replaced the link with a file");
  step("ok: the link is still a link");
  step("passed");
} catch (error) {
  console.error(`e2e: FAILED: ${error.message}`);
  process.exitCode = 1;
} finally {
  for (const child of children) child.kill();
}
