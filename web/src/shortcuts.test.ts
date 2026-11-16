import { test } from "node:test";
import assert from "node:assert/strict";
import fc from "fast-check";
import { find, keyName, matches, modifierCount, parseBinding, shortcuts, type KeyLike, type Scope } from "./shortcuts.ts";

const overlaps = (a: Scope, b: Scope): boolean => a === b || a === "global" || b === "global" || a === "command" || b === "command";

test("no two shortcuts in overlapping scopes share a binding", () => {
  for (const mac of [true, false]) {
    const all = shortcuts().flatMap((s) => s.keys.map((key) => ({ s, b: JSON.stringify(parseBinding(key, mac)) })));
    for (const [i, x] of all.entries()) {
      for (const y of all.slice(i + 1)) {
        if (x.s !== y.s && overlaps(x.s.scope, y.s.scope)) assert.notEqual(x.b, y.b, `${x.s.action} and ${y.s.action}`);
      }
    }
  }
});

const codes = fc.oneof(
  fc.constantFrom(..."ABCDEFGHIJKLMNOPQRSTUVWXYZ").map((c) => `Key${c}`),
  fc.integer({ min: 0, max: 9 }).map((d) => `Digit${d}`),
  fc.constantFrom("Quote", "Slash", "Enter", "Backspace", "ArrowUp", "Escape"),
);

const events = fc.record({
  code: codes,
  key: fc.string({ minLength: 1, maxLength: 2 }),
  metaKey: fc.boolean(),
  ctrlKey: fc.boolean(),
  altKey: fc.boolean(),
  shiftKey: fc.boolean(),
});

// For named keys the browser sets key to the code.
const normalize = (event: KeyLike): KeyLike => (/^(Key|Digit|Quote|Slash)/.test(event.code) ? event : { ...event, key: event.code });

function bindingOf(event: KeyLike): string {
  const mods = [event.metaKey && "Cmd", event.ctrlKey && "Ctrl", event.altKey && "Alt", event.shiftKey && "Shift"].filter(Boolean);
  return [...mods, keyName(event)].join("-");
}

test("an event matches its own binding and no binding with one modifier flipped", () => {
  fc.assert(
    fc.property(events.map(normalize), fc.boolean(), fc.constantFrom("metaKey", "ctrlKey", "altKey", "shiftKey"), (event, mac, flip) => {
      const binding = bindingOf(event);
      assert.ok(matches(binding, event, mac));
      assert.ok(!matches(binding, { ...event, [flip]: !event[flip as keyof KeyLike] }, mac));
    }),
  );
});

test("keyName ignores the character that Shift or the layout produces", () => {
  fc.assert(
    fc.property(codes.filter((c) => !/^(Enter|Backspace|ArrowUp|Escape)$/.test(c)), fc.string({ minLength: 1, maxLength: 1 }), (code, key) => {
      const base = { code, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false };
      assert.equal(keyName({ ...base, key }), keyName({ ...base, key: "?" }));
    }),
  );
});

test("in a terminal only bindings with two or more modifiers apply", () => {
  fc.assert(
    fc.property(events.map(normalize), fc.boolean(), (event, mac) => {
      const hit = find(event, ["global", "cell"], mac, true);
      if (hit) assert.ok(hit.keys.some((key) => modifierCount(key, mac) >= 2 && matches(key, event, mac)));
    }),
  );
});

test("every shortcut is found by an event built from its binding", () => {
  for (const mac of [true, false]) {
    for (const s of shortcuts()) {
      for (const key of s.keys) {
        const b = parseBinding(key, mac);
        const code = /^[a-z]$/.test(b.key) ? `Key${b.key.toUpperCase()}` : /^[0-9]$/.test(b.key) ? `Digit${b.key}` : b.key === "'" ? "Quote" : b.key;
        const event = { key: b.key, code, metaKey: b.meta, ctrlKey: b.ctrl, altKey: b.alt, shiftKey: b.shift };
        assert.equal(find(event, [s.scope], mac)?.action, s.action, key);
      }
    }
  }
});
