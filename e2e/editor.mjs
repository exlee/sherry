// End-to-end test of the editor in headless Chrome, driven over CDP.
//
// Starts `sherry edit` on a new notebook (the built-in template), opens it in
// headless Chrome, checks that the cells run, moves the slider and checks
// that the dependent cell reruns, then saves a screenshot.
//
// Usage: node e2e/editor.mjs [SHERRY_BIN]   (CHROME=path overrides the browser)
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, writeFileSync, mkdirSync } from "node:fs";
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
    this.ws.addEventListener("message", (event) => {
      const msg = JSON.parse(event.data);
      const waiter = this.pending.get(msg.id);
      if (!waiter) return;
      this.pending.delete(msg.id);
      msg.error ? waiter.fail(new Error(JSON.stringify(msg.error))) : waiter.ok(msg.result);
    });
  }
  open() {
    return new Promise((ok) => this.ws.addEventListener("open", ok, { once: true }));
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

try {
  const notebook = join(dir, "demo.sh");
  const url = await start(sherryBin, ["edit", "--no-open", "--run", notebook], /http:\/\/\S+/, "stdout");
  step(`sherry at ${url}`);

  const browserWS = await start(
    chrome,
    ["--headless=new", "--disable-gpu", "--no-first-run", `--user-data-dir=${join(dir, "profile")}`, "--remote-debugging-port=0", "--window-size=1200,1800"],
    /ws:\/\/\S+/,
    "stderr",
  );
  const cdp = new CDP(browserWS);
  await cdp.open();
  const { targetId } = await cdp.send("Target.createTarget", { url });
  const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
  await cdp.send("Runtime.enable", {}, sessionId);

  await waitFor(cdp, sessionId, text("COUNT=5 QUERY=bash notebook ENGINE=ddg"), "first cell ran with widget defaults");
  await waitFor(cdp, sessionId, text("words: 1 2 3 4 5"), "second cell read WORDS from the first cell");
  await waitFor(cdp, sessionId, `document.querySelector('.ui-form form[action^="https://duckduckgo.com"]')`, "sherry ui form rendered");

  await cdp.send("Runtime.evaluate", {
    expression: `(() => { const s = document.querySelector('input[type=range]'); s.value = "3"; s.dispatchEvent(new Event("input", { bubbles: true })); })()`,
  }, sessionId);
  await waitFor(cdp, sessionId, `${text("words: 1 2 3 ")} && !${text("words: 1 2 3 4")}`, "slider change reran the dependent cell");

  const shot = await cdp.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true }, sessionId);
  mkdirSync("e2e/out", { recursive: true });
  writeFileSync("e2e/out/editor.png", Buffer.from(shot.data, "base64"));
  step("screenshot e2e/out/editor.png");
  step("passed");
} catch (error) {
  console.error(`e2e: FAILED: ${error.message}`);
  process.exitCode = 1;
} finally {
  for (const child of children) child.kill();
}
