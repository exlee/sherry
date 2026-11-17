import { test } from "node:test";
import assert from "node:assert/strict";

import { joinPicked, matches, picked } from "./choices.ts";
import type { Choice } from "./protocol.ts";

function randomWord(rand: () => number): string {
  const letters = "abcdefghijklmnopqrstuvwxyz";
  const length = 1 + Math.floor(rand() * 6);
  let word = "";
  for (let i = 0; i < length; i++) word += letters[Math.floor(rand() * letters.length)];
  return word;
}

// A small deterministic generator, so that a failure repeats.
function seeded(seed: number): () => number {
  let state = seed;
  return () => {
    state = (state * 1103515245 + 12345) % 2147483648;
    return state / 2147483648;
  };
}

function randomChoices(rand: () => number): Choice[] {
  const seen = new Set<string>();
  const choices: Choice[] = [];
  const count = 1 + Math.floor(rand() * 8);
  for (let i = 0; i < count; i++) {
    const value = randomWord(rand);
    if (seen.has(value)) continue;
    seen.add(value);
    choices.push({ value, label: `${randomWord(rand)} ${randomWord(rand)}` });
  }
  return choices;
}

test("joinPicked keeps option order and round-trips through picked", () => {
  for (let seed = 1; seed <= 200; seed++) {
    const rand = seeded(seed);
    const choices = randomChoices(rand);
    const chosen = new Set(choices.filter(() => rand() < 0.5).map((c) => c.value));
    const shuffled = new Set([...chosen].sort(() => rand() - 0.5));
    const value = joinPicked(choices, shuffled);
    assert.deepEqual(picked(value), chosen);
    assert.equal(joinPicked(choices, picked(value)), value);
    const order = value === "" ? [] : value.split(",").map((v) => choices.findIndex((c) => c.value === v));
    assert.deepEqual(order, [...order].sort((a, b) => a - b));
  }
});

test("matches finds every choice by any part of its label or value, in any case", () => {
  for (let seed = 1; seed <= 200; seed++) {
    const rand = seeded(seed);
    for (const choice of randomChoices(rand)) {
      const source = rand() < 0.5 ? choice.label : choice.value;
      const start = Math.floor(rand() * source.length);
      const part = source.slice(start, start + 1 + Math.floor(rand() * 3));
      assert.ok(matches(choice, part.toUpperCase()), `${part} in ${JSON.stringify(choice)}`);
      assert.ok(matches(choice, ""));
      assert.ok(!matches(choice, `${choice.label}${choice.value}#`));
    }
  }
});
