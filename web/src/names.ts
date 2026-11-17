// Default names of new cells: a short random word. The saved script turns
// a name into the function cell_NAME, so the characters stay valid there.

export const NAME_ALPHABET = "abcdefghijklmnopqrstuvwxyz0123456789";
export const NAME_LENGTH = 6;

// shortName returns a name that is not in taken. random returns numbers in
// [0, 1), like Math.random.
export function shortName(taken: ReadonlySet<string>, random: () => number = Math.random): string {
  for (;;) {
    let name = "";
    for (let i = 0; i < NAME_LENGTH; i++) name += NAME_ALPHABET[Math.floor(random() * NAME_ALPHABET.length)];
    if (!taken.has(name)) return name;
  }
}
