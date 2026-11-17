// Choices of option, radio and multiselect widgets. The kernel parses
// options= into choices (internal/notebook/widget.go).

import type { Choice } from "./protocol.ts";

// CHOICE_SEP joins the values of a multiselect. It mirrors ChoiceSep in
// internal/notebook/widget.go.
export const CHOICE_SEP = ",";

// matches reports whether a search query finds the choice: every word of
// the query is in the label or the value, ignoring case.
export function matches(choice: Choice, query: string): boolean {
  const text = `${choice.label} ${choice.value}`.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter((word) => word !== "")
    .every((word) => text.includes(word));
}

// picked returns the values of a multiselect value.
export function picked(value: string | undefined): Set<string> {
  return new Set((value ?? "").split(CHOICE_SEP).filter((item) => item !== ""));
}

// joinPicked returns the multiselect value for the picked values, in
// option order, as the kernel stores it.
export function joinPicked(choices: Choice[], values: Set<string>): string {
  return choices
    .filter((choice) => values.has(choice.value))
    .map((choice) => choice.value)
    .join(CHOICE_SEP);
}
