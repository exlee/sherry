import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { lastShared, merge, pairById, pairByText, same, sameNotebook, type LocalCell, type Source } from "./merge.ts";

// An edit list turns a notebook into a later version of it.
type Edit = { op: "body" | "marker" | "delete" | "insert" | "move"; at: number; to: number };
const edits = fc.array(fc.record({ op: fc.constantFrom("body", "marker", "delete", "insert", "move"), at: fc.nat(9), to: fc.nat(9) }), { maxLength: 6 }) as fc.Arbitrary<Edit[]>;

const notebook = fc.nat(5).map((n) => Array.from({ length: n }, (_, i): Source => ({ id: `c${i}`, marker: `### m${i}:\n`, body: `echo ${i}\n` })));

// apply gives every edit a text with the tag and the edit index, so each
// edit can be found in the result.
function apply(cells: Source[], list: Edit[], tag: string): Source[] {
  const out = cells.map((cell) => ({ ...cell }));
  list.forEach(({ op, at, to }, n) => {
    const i = out.length ? at % out.length : 0;
    const cell = out[i];
    if (op === "insert") out.splice(at % (out.length + 1), 0, { id: `${tag}${n}`, marker: `### ${tag}${n}:\n`, body: `${tag} new ${n}\n` });
    else if (!cell) return;
    else if (op === "delete") out.splice(i, 1);
    else if (op === "move") out.splice(to % out.length, 0, ...out.splice(i, 1));
    else cell[op] = op === "body" ? `${tag} body ${n}\n` : `### ${tag}${n}:\n`;
  });
  return out;
}

// reopen gives the cells the IDs of a new kernel.
const reopen = (cells: Source[]): Source[] => cells.map((cell, i) => ({ ...cell, id: `c${i}` }));

let next = 0;
const fresh = (): string => `fresh${next++}`;

// A restart pairs by text, a running kernel keeps the IDs.
const scenario = fc.record({ base: notebook, mine: edits, theirs: edits, restart: fc.boolean() });

function run(base: Source[], local: LocalCell[], remote: Source[], restart: boolean) {
  const there = restart ? reopen(remote) : remote;
  return merge(base, local, there, (restart ? pairByText : pairById)(base, there), fresh);
}

test("a tab without edits takes the version of the kernel", () => {
  fc.assert(
    fc.property(scenario, ({ base, theirs, restart }) => {
      const remote = apply(base, theirs, "theirs");
      const result = run(base, base, remote, restart);
      assert.ok(sameNotebook(result, remote));
      assert.ok(result.every((cell) => !cell.theirs));
    }),
  );
});

test("edits made while the kernel kept its version all stay, in order", () => {
  fc.assert(
    fc.property(scenario, ({ base, mine, restart }) => {
      const local = apply(base, mine, "mine");
      const result = run(base, local, base, restart);
      assert.ok(sameNotebook(result, local), JSON.stringify(result));
      assert.ok(result.every((cell) => !cell.theirs));
    }),
  );
});

test("edits on both sides all survive, in the text or as the other version", () => {
  fc.assert(
    fc.property(scenario, ({ base, mine, theirs, restart }) => {
      const local = apply(base, mine, "mine");
      const remote = apply(base, theirs, "theirs");
      const result = run(base, local, remote, restart);
      const shown = new Set(result.flatMap((cell) => [cell.marker, cell.body]));
      const offered = new Set(result.flatMap((cell) => (cell.theirs ? [cell.theirs.marker, cell.theirs.body] : [])));
      const old = new Set(base.flatMap((cell) => [cell.marker, cell.body]));
      for (const text of local.flatMap((cell) => [cell.marker, cell.body])) assert.ok(old.has(text) || shown.has(text), `lost mine ${text}`);
      for (const text of remote.flatMap((cell) => [cell.marker, cell.body])) assert.ok(old.has(text) || shown.has(text) || offered.has(text), `lost theirs ${text}`);
      assert.equal(new Set(result.map((cell) => cell.id)).size, result.length, "IDs repeat");
    }),
  );
});

test("a conflict stays open through later changes until a side gives in", () => {
  fc.assert(
    fc.property(scenario, edits, ({ base, mine, theirs }, later) => {
      const remote = apply(base, theirs, "theirs");
      const local = run(base, apply(base, mine, "mine"), remote, false);
      const after = apply(remote, later, "later");
      const result = run(remote, local, after, false);
      for (const before of local.filter((cell) => cell.theirs)) {
        const now = result.find((cell) => cell.local === before.id);
        assert.ok(now, "the conflicting cell is gone");
        const file = after.find((cell) => cell.id === before.id);
        if (file) assert.ok(same(now.theirs ?? now, file), JSON.stringify({ now, file }));
      }
    }),
  );
});

test("a save that the kernel applied before the connection broke is the base", () => {
  const texts = (cells: Source[]): string[] => cells.map((cell) => cell.marker + cell.body).sort();
  fc.assert(
    fc.property(notebook, edits, edits, (base, first, second) => {
      const sent = [apply(base, first, "first"), apply(apply(base, first, "first"), second, "second")];
      for (const version of sent) {
        // The saved file is sorted and the new kernel numbers the cells again.
        const remote = reopen([...version].reverse());
        assert.deepEqual(texts(lastShared(base, sent, remote)), texts(version));
      }
    }),
  );
});
