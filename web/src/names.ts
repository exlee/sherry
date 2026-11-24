// Default names of new cells: an adjective and a noun, as in "quiet_heron".
// Names stay letters and "_", so they are valid in ${CELL[name]} and in
// bash names. When every pair is taken, a number follows the pair.

export const ADJECTIVES = [
  "amber", "bold", "brave", "bright", "calm", "clever", "cosy", "crisp",
  "eager", "fancy", "gentle", "glad", "golden", "happy", "jolly", "keen",
  "kind", "lively", "lucky", "mellow", "merry", "nimble", "proud", "quick",
  "quiet", "rapid", "silver", "steady", "sunny", "swift", "tidy", "witty",
];

export const NOUNS = [
  "badger", "beaver", "bison", "crane", "falcon", "ferret", "finch", "gecko",
  "heron", "ibis", "koala", "lemur", "lynx", "marten", "moose", "newt",
  "otter", "owl", "panda", "pika", "puffin", "quail", "raven", "robin",
  "salmon", "seal", "sparrow", "stoat", "tapir", "toucan", "walrus", "wren",
];

// SEPARATOR joins the adjective and the noun.
export const SEPARATOR = "_";

// shortName returns a name that is not in taken. random returns numbers in
// [0, 1), like Math.random.
export function shortName(taken: ReadonlySet<string>, random: () => number = Math.random): string {
  const pick = (words: readonly string[]) => words[Math.floor(random() * words.length)];
  const tries = ADJECTIVES.length * NOUNS.length;
  for (let attempt = 0; ; attempt++) {
    let name = pick(ADJECTIVES) + SEPARATOR + pick(NOUNS);
    if (attempt >= tries) name += SEPARATOR + String(attempt - tries + 2);
    if (!taken.has(name)) return name;
  }
}
