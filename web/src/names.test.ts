import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { NAME_ALPHABET, NAME_LENGTH, shortName } from "./names.ts";

// seeded returns a mulberry32 generator, so a test run is repeatable.
function seeded(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 2 ** 32;
  };
}

test("a new name is free, has the set length and uses only the alphabet", () => {
  fc.assert(
    fc.property(fc.integer(), fc.integer({ min: 0, max: 50 }), (seed, takenCount) => {
      const random = seeded(seed);
      const taken = new Set<string>();
      for (let r = 0; r < takenCount; r++) taken.add(shortName(taken, random));
      const name = shortName(taken, random);
      assert.equal(taken.has(name), false);
      assert.equal(name.length, NAME_LENGTH);
      for (const ch of name) assert.ok(NAME_ALPHABET.includes(ch));
    }),
  );
});
