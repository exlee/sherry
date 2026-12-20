// Three-way merge of the notebook: the cells in this tab, the cells of the
// kernel, and the base, the last version that both had.

export interface Text {
  marker: string;
  body: string;
}

export interface Source extends Text {
  id: string;
}

// LocalCell is a cell of the tab. theirs is set while the user has not
// resolved a conflict: it is the version in the file.
export interface LocalCell extends Source {
  theirs?: Text;
}

// Merged is a cell of the result. local and remote are the IDs of the cells
// that it came from; id is the remote one when there is one.
export interface Merged extends LocalCell {
  local?: string;
  remote?: string;
}

const trimmed = (text: string): string => text.replace(/[ \t\r\n]+$/, "");

// A save and a load drop trailing blank lines, so they make no difference.
export function same(a: Text, b: Text): boolean {
  return trimmed(a.marker) === trimmed(b.marker) && trimmed(a.body) === trimmed(b.body);
}

export function sameNotebook(a: readonly Text[], b: readonly Text[]): boolean {
  return a.length === b.length && a.every((cell, i) => same(cell, b[i] as Text));
}

// pairById pairs the cells of two versions from one kernel.
export function pairById(base: readonly Source[], remote: readonly Source[]): Map<string, string> {
  const ids = new Set(remote.map((cell) => cell.id));
  return new Map(base.filter((cell) => ids.has(cell.id)).map((cell) => [cell.id, cell.id]));
}

// pairByText pairs the cells of two versions with unrelated IDs, as after a
// restart: equal cells first, then equal markers, equal bodies and equal
// positions. The result maps base IDs to remote IDs.
export function pairByText(base: readonly Source[], remote: readonly Source[]): Map<string, string> {
  const pairs = new Map<string, string>();
  const used = new Set<string>();
  const pass = (match: (b: Source, r: Source, i: number, j: number) => boolean): void => {
    base.forEach((b, i) => {
      if (pairs.has(b.id)) return;
      const found = remote.find((r, j) => !used.has(r.id) && match(b, r, i, j));
      if (!found) return;
      pairs.set(b.id, found.id);
      used.add(found.id);
    });
  };
  pass(same);
  pass((b, r) => trimmed(b.marker) === trimmed(r.marker));
  pass((b, r) => trimmed(b.body) !== "" && trimmed(b.body) === trimmed(r.body));
  pass((_b, _r, i, j) => i === j);
  return pairs;
}

// lastShared returns the newest version that the kernel has seen: a save
// from sent that was applied before the connection broke, or else base.
export function lastShared(base: Source[], sent: readonly Source[][], remote: readonly Source[]): Source[] {
  const key = (cells: readonly Source[]): string => JSON.stringify(cells.map((cell) => [trimmed(cell.marker), trimmed(cell.body)].join("\n")).sort());
  const want = key(remote);
  return [...sent].reverse().find((cells) => key(cells) === want) ?? base;
}

// mergeCell takes each of marker and body from the side that changed it.
// When both sides changed one, the result keeps the local text, and theirs
// is the remote cell.
function mergeCell(base: Text, local: LocalCell, remote: Text): Text & { theirs?: Text } {
  let conflict = local.theirs !== undefined;
  const pick = (field: keyof Text): string => {
    const [b, l, r] = [trimmed(base[field]), trimmed(local[field]), trimmed(remote[field])];
    if (r === b || l === r) return local[field];
    if (l === b) return remote[field];
    conflict = true;
    return local[field];
  };
  const mine = { marker: pick("marker"), body: pick("body") };
  return conflict && !same(mine, remote) ? { ...mine, theirs: { marker: remote.marker, body: remote.body } } : mine;
}

// merge combines the edits of the tab with the edits of the kernel. pairs
// maps base IDs to remote IDs and fresh makes an unused cell ID. No edit is
// dropped: an edited cell survives a delete on the other side.
export function merge(base: readonly Source[], local: readonly LocalCell[], remote: readonly Source[], pairs: ReadonlyMap<string, string>, fresh: () => string): Merged[] {
  const localById = new Map(local.map((cell) => [cell.id, cell]));
  const baseById = new Map(base.map((cell) => [cell.id, cell]));
  const baseOf = new Map([...pairs].map(([b, r]) => [r, baseById.get(b)]));
  const added = local.filter((cell) => !baseById.has(cell.id));

  // The merged cells, by the same key on both sides.
  const merged = new Map<string, Merged>();
  const remoteKeys: string[] = [];
  const localKeys = new Map<string, string>();

  for (const cell of remote) {
    const before = baseOf.get(cell.id);
    let mine: LocalCell | undefined;
    if (before) {
      mine = localById.get(before.id);
      // Deleted here and unchanged there.
      if (!mine && same(before, cell)) continue;
    } else {
      mine = added.find((own) => !localKeys.has(own.id) && same(own, cell));
    }
    const key = `remote ${cell.id}`;
    const text = mine ? mergeCell(before ?? cell, mine, cell) : { marker: cell.marker, body: cell.body };
    merged.set(key, { ...text, id: cell.id, remote: cell.id, ...(mine && { local: mine.id }) });
    remoteKeys.push(key);
    if (mine) localKeys.set(mine.id, key);
  }

  const remoteIds = new Set(remote.map((cell) => cell.id));
  for (const cell of local) {
    if (localKeys.has(cell.id)) continue;
    const before = baseById.get(cell.id);
    // Deleted there and unchanged here.
    if (before && !cell.theirs && same(before, cell)) continue;
    const key = `local ${cell.id}`;
    const id = before || remoteIds.has(cell.id) ? fresh() : cell.id;
    merged.set(key, { id, marker: cell.marker, body: cell.body, local: cell.id });
    localKeys.set(cell.id, key);
  }

  const localOrder = local.flatMap((cell) => localKeys.get(cell.id) ?? []);
  const baseOrder = base.flatMap((cell) => localKeys.get(cell.id) ?? []);
  const inBase = new Set(baseOrder);
  const moved = localOrder.filter((key) => inBase.has(key)).some((key, i) => key !== baseOrder[i]);
  const order = moved ? interleave(localOrder, remoteKeys) : interleave(remoteKeys, localOrder);
  return order.map((key) => merged.get(key) as Merged);
}

// interleave adds the keys that only other has to first, each one after the
// key that it follows in other.
function interleave(first: readonly string[], other: readonly string[]): string[] {
  const result = [...first];
  let at = 0;
  for (const key of other) {
    const index = result.indexOf(key);
    if (index < 0) result.splice(at, 0, key);
    at = (index < 0 ? at : index) + 1;
  }
  return result;
}
