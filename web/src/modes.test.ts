import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { END_LINES, isBounded, MARKER, MODES, ModeSplitter, parseCSV, prettyJSON, step, TEXT_STATE, type ModeEvent } from "./modes.ts";

function run(chunks: string[]): ModeEvent[] {
  const splitter = new ModeSplitter();
  const out: ModeEvent[] = [];
  for (const chunk of chunks) out.push(...splitter.feed(chunk));
  out.push(...splitter.flush());
  const merged: ModeEvent[] = [];
  for (const event of out) {
    const last = merged[merged.length - 1];
    if (event.kind === "text" && last?.kind === "text") last.text += event.text;
    else merged.push({ ...event });
  }
  return merged;
}

function cut(stream: string, cuts: number[]): string[] {
  const chunks: string[] = [];
  let at = 0;
  for (const n of cuts) {
    const end = Math.min(stream.length, at + (n % 9) + 1);
    chunks.push(stream.slice(at, end));
    at = end;
  }
  chunks.push(stream.slice(at));
  return chunks;
}

const mode = fc.constantFrom(...MODES);
// A line without a newline that is never a marker.
const plain = fc.string().map((s) => "x" + s.replaceAll("\n", " "));
const line = fc.oneof(
  plain.map((text) => ({ text })),
  mode.map((name) => ({ mode: name })),
);

test("marker lines become mode events in order, other lines stay text", () => {
  fc.assert(
    fc.property(fc.array(line), fc.array(fc.nat()), (lines, cuts) => {
      const stream = lines.map((l) => ("mode" in l ? `${MARKER} ${l.mode}` : l.text) + "\n").join("");
      const events = run(cut(stream, cuts));
      const modes = events.flatMap((e) => (e.kind === "mode" ? [e.mode] : []));
      const text = events.flatMap((e) => (e.kind === "text" ? [e.text] : [])).join("");
      assert.deepEqual(modes, lines.flatMap((l) => ("mode" in l ? [l.mode] : [])));
      assert.equal(text, lines.flatMap((l) => ("text" in l ? [l.text + "\n"] : [])).join(""));
    }),
  );
});

test("chunking does not change the events", () => {
  const piece = fc.oneof(fc.string(), fc.constant("\n"), fc.constant(MARKER), mode);
  fc.assert(
    fc.property(fc.array(piece), fc.array(fc.nat()), (pieces, cuts) => {
      const stream = pieces.join("");
      assert.deepEqual(run(cut(stream, cuts)), run([stream]));
    }),
  );
});

test("a marker inside a line is text", () => {
  fc.assert(
    fc.property(plain, mode, (before, name) => {
      const stream = `${before}${MARKER} ${name}\n`;
      assert.deepEqual(run([stream]), [{ kind: "text", text: stream }]);
    }),
  );
});

test("prettyJSON keeps the value of a document and of JSON lines", () => {
  fc.assert(
    fc.property(fc.array(fc.jsonValue(), { minLength: 1 }), (values) => {
      const doc = prettyJSON(JSON.stringify(values[0]));
      assert.notEqual(doc, null);
      assert.deepEqual(JSON.parse(doc as string), JSON.parse(JSON.stringify(values[0])));
      const lines = prettyJSON(values.map((v) => JSON.stringify(v)).join("\n"));
      assert.notEqual(lines, null);
    }),
  );
});

test("prettyJSON returns null for broken JSON", () => {
  assert.equal(prettyJSON("{"), null);
});

test("parseCSV reads back quoted rows", () => {
  const field = fc.string();
  fc.assert(
    fc.property(fc.array(fc.array(field, { minLength: 2, maxLength: 4 }), { minLength: 1 }), (rows) => {
      const quote = (f: string) => `"${f.replaceAll('"', '""')}"`;
      const text = rows.map((r) => r.map(quote).join(",")).join("\r\n");
      assert.deepEqual(parseCSV(text), rows);
    }),
  );
});

test("a bounded mode ends at its end line and the sticky mode resumes", () => {
  const bounded = MODES.filter(isBounded);
  const sticky = MODES.filter((m) => !isBounded(m));
  fc.assert(
    fc.property(fc.array(fc.constantFrom(...MODES)), fc.constantFrom(...sticky), fc.constantFrom(...bounded), (before, last, open) => {
      let state = TEXT_STATE;
      for (const mode of [...before, last]) state = step(state, { kind: "mode", mode }).state;
      state = step(state, { kind: "mode", mode: open }).state;
      assert.equal(state.mode, open);
      const line = END_LINES[open] as string;
      const closed = step(state, { kind: "end", mode: open, line });
      assert.ok(closed.changed);
      assert.equal(closed.state.mode, last);
      assert.equal(step(closed.state, { kind: "end", mode: open, line }).changed, false);
    }),
  );
});

test("end lines split out of the stream at the start of a line", () => {
  fc.assert(
    fc.property(fc.constantFrom(...MODES.filter(isBounded)), plain, fc.array(fc.nat()), (mode, text, cuts) => {
      const line = END_LINES[mode] as string;
      const events = run(cut(`${text}\n${line}\n${text}${line}\n`, cuts));
      assert.deepEqual(events.filter((e) => e.kind === "end").map((e) => e.mode), [mode]);
    }),
  );
});
