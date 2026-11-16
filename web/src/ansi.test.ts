import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { Parser, type Segment } from "./ansi.ts";

function run(chunks: string[]): Segment[] {
  const parser = new Parser();
  const out: Segment[] = [];
  for (const chunk of chunks) out.push(...parser.feed(chunk));
  out.push(...parser.flush());
  return merge(out);
}

// merge joins adjacent text segments of equal style.
function merge(segments: Segment[]): Segment[] {
  const out: Segment[] = [];
  for (const segment of segments) {
    const last = out[out.length - 1];
    if (segment.kind === "text" && last?.kind === "text" && JSON.stringify(last.style) === JSON.stringify(segment.style)) {
      last.text += segment.text;
    } else {
      out.push(segment.kind === "text" ? { ...segment } : segment);
    }
  }
  return out;
}

const piece = fc.oneof(
  fc.string(),
  fc.constantFrom("\x1b[31m", "\x1b[0m", "\x1b[1;38;5;200m", "\x1b]0;t\x07", "\x1b[2K", "\r", "\r\n", "\n", "\x1b", "\x1b["),
);

test("chunking does not change the segments", () => {
  fc.assert(
    fc.property(fc.array(piece), fc.array(fc.nat()), (pieces, cuts) => {
      const stream = pieces.join("");
      const chunks: string[] = [];
      let at = 0;
      for (const cut of cuts) {
        const end = Math.min(stream.length, at + (cut % 7) + 1);
        chunks.push(stream.slice(at, end));
        at = end;
      }
      chunks.push(stream.slice(at));
      assert.deepEqual(run(chunks), run([stream]));
    }),
  );
});

test("plain text passes through", () => {
  fc.assert(
    fc.property(fc.string().filter((s) => !/[\x1b\r\n]/.test(s)), (text) => {
      const segments = run([text]);
      const got = segments.map((s) => (s.kind === "text" ? s.text : "")).join("");
      assert.equal(got, text);
    }),
  );
});

test("reset clears every style", () => {
  fc.assert(
    fc.property(fc.array(fc.integer({ min: 1, max: 107 })), fc.string({ minLength: 1 }).filter((s) => !/[\x1b\r\n]/.test(s)), (params, text) => {
      const segments = run([`\x1b[${params.join(";")}m\x1b[0m${text}`]);
      assert.deepEqual(segments, [{ kind: "text", text, style: {} }]);
    }),
  );
});
