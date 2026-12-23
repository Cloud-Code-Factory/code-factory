// Two quick spaces after a word make a full stop, as on a phone's own keyboard. The keyboard can't do it in the
// terminal itself: xterm sends each space on and keeps it out of its hidden input, so the keyboard never sees the first
// one. The compose box is an ordinary text field, where the keyboard still does it.
const QUICK_MS = 700; // the most time between the two spaces
const KEPT = 64; // how much of what was typed is remembered, for backspaces back into it

// A word's end (a letter, a digit, or a quote or bracket closing one) and one space. Not punctuation, nor a space on its
// own: a space also toggles an option in Claude's prompts.
const WORD_THEN_SPACE = /[\p{L}\p{N}][)\]"'’”]* $/u;

// doubleSpace follows what is typed into a terminal. typed takes each piece as xterm gives it and returns what to send:
// the piece itself, or for a second quick space, a backspace over the first and ". ". reset forgets what came before,
// for input that didn't come through typed and may have moved the cursor.
export function doubleSpace(now: () => number = () => performance.now()) {
  let before = "";
  let spaceAt = -Infinity;
  const reset = () => {
    before = "";
    spaceAt = -Infinity;
  };
  const typed = (data: string): string => {
    const quick = now() - spaceAt < QUICK_MS;
    spaceAt = -Infinity;
    if (data === "\x7f") {
      before = before.slice(0, -1);
      return data;
    }
    // Any other key (Enter, an arrow, Esc) may have moved the cursor.
    if (/\p{Cc}/u.test(data)) {
      reset();
      return data;
    }
    if (data === " " && quick && WORD_THEN_SPACE.test(before)) {
      before = `${before.slice(0, -1)}. `;
      return "\x7f. ";
    }
    before = (before + data).slice(-KEPT);
    if (data.endsWith(" ")) spaceAt = now();
    return data;
  };
  return { typed, reset };
}
