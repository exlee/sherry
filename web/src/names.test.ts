import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { ADJECTIVES, NOUNS, SEPARATOR, shortName } from "./names.ts";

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

test("a new name is free and starts with an adjective and a noun", () => {
  fc.assert(
    fc.property(fc.integer(), fc.integer({ min: 0, max: 50 }), (seed, takenCount) => {
      const random = seeded(seed);
      const taken = new Set<string>();
      for (let r = 0; r < takenCount; r++) taken.add(shortName(taken, random));
      const name = shortName(taken, random);
      assert.equal(taken.has(name), false);
      const [adjective = "", noun = ""] = name.split(SEPARATOR);
      assert.ok(ADJECTIVES.includes(adjective));
      assert.ok(NOUNS.includes(noun));
    }),
  );
});

test("a name stays free when every pair is taken", () => {
  const taken = new Set(ADJECTIVES.flatMap((adjective) => NOUNS.map((noun) => adjective + SEPARATOR + noun)));
  fc.assert(
    fc.property(fc.integer(), (seed) => {
      assert.equal(taken.has(shortName(taken, seeded(seed))), false);
    }),
  );
});
