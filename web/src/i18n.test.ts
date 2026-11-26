import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import fc from "fast-check";
import { FALLBACK, I18N_ATTRS, LOCALES, en, format, pickLocale, placeholders, setLocale, t, type Key } from "./i18n.ts";

const lang = fc.stringMatching(/^[a-z]{2,3}$/);
const region = fc.stringMatching(/^[A-Z]{2}$/);
const name = fc.stringMatching(/^[a-z][a-z0-9_]{0,8}$/);

test("every locale has only English keys with the same placeholders", () => {
  for (const [tag, catalog] of Object.entries(LOCALES)) {
    for (const [key, message] of Object.entries(catalog)) {
      assert.ok(Object.hasOwn(en, key), `${tag}: ${key} is not in the English catalog`);
      assert.deepEqual(placeholders(message), placeholders(en[key as Key]), `${tag}: ${key}`);
    }
  }
});

test("every message key that index.html names is in the English catalog", () => {
  const html = readFileSync(new URL("../index.html", import.meta.url), "utf8");
  const keys = Object.keys(I18N_ATTRS).flatMap((attr) => [...html.matchAll(new RegExp(`${attr}="([^"]+)"`, "g"))].map((m) => m[1] ?? ""));
  assert.ok(keys.length > 0);
  for (const key of keys) assert.ok(Object.hasOwn(en, key), key);
});

test("format fills every given placeholder and keeps the others", () => {
  fc.assert(
    fc.property(fc.uniqueArray(name, { minLength: 2 }), fc.array(fc.string().filter((s) => !s.includes("|"))), (names, values) => {
      const [kept, ...given] = names as [string, ...string[]];
      const template = names.map((n) => `{${n}}`).join("|");
      const params = Object.fromEntries(given.map((n, i) => [n, values[i] ?? ""]));
      const parts = format(template, params).split("|");
      assert.equal(parts[0], `{${kept}}`);
      given.forEach((n, i) => assert.equal(parts[i + 1], params[n]));
    }),
  );
});

test("pickLocale returns an available tag or the fallback", () => {
  fc.assert(
    fc.property(fc.array(fc.string()), fc.array(lang), (wanted, available) => {
      const picked = pickLocale(wanted, available);
      assert.ok(available.includes(picked) || picked === FALLBACK);
    }),
  );
});

test("pickLocale takes the first wanted language, with or without region and case", () => {
  fc.assert(
    fc.property(lang, region, fc.array(lang), fc.boolean(), (first, reg, rest, upper) => {
      const tag = `${first}-${reg}`;
      assert.equal(pickLocale([upper ? tag.toUpperCase() : tag, ...rest], [...rest, first]), first);
    }),
  );
});

test("pickLocale prefers the exact region over the base language", () => {
  fc.assert(fc.property(lang, region, (l, reg) => pickLocale([`${l}-${reg}`], [l, `${l}-${reg}`]) === `${l}-${reg}`));
});

test("a key that the locale leaves out falls back to English", () => {
  const key = Object.keys(en)[0] as Key;
  LOCALES["xx"] = {};
  try {
    setLocale("xx");
    assert.equal(t(key), format(en[key]));
  } finally {
    delete LOCALES["xx"];
    setLocale(FALLBACK);
  }
});
