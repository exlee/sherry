// Tag filter: the page shows the cells with a selected tag. Cells without
// tags always show. The selection lives in the URL hash, so a link can carry
// it: #tags=devops,vendor.

export const HASH_KEY = "tags";
const SEPARATOR = ",";

// allTags lists every tag once, in the order of first use.
export function allTags(cells: readonly (readonly string[])[]): string[] {
  return [...new Set(cells.flat())];
}

// shown reports whether a cell with tags passes the selection.
export function shown(tags: readonly string[], selected: ReadonlySet<string>): boolean {
  return selected.size === 0 || tags.length === 0 || tags.some((tag) => selected.has(tag));
}

export function parseHash(hash: string): Set<string> {
  const value = new URLSearchParams(hash.replace(/^#/, "")).get(HASH_KEY) ?? "";
  return new Set(value.split(SEPARATOR).filter((tag) => tag !== ""));
}

// formatHash writes the selection into hash and keeps its other keys.
export function formatHash(hash: string, selected: ReadonlySet<string>): string {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  if (selected.size) params.set(HASH_KEY, [...selected].join(SEPARATOR));
  else params.delete(HASH_KEY);
  const text = params.toString();
  return text ? `#${text}` : "";
}
