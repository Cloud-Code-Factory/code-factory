import type { IClipboardProvider } from "@xterm/addon-clipboard";

// ASKED_MS is how soon after the user's last click or key in the terminal a copy counts as theirs: long enough for
// tmux's OSC 52 to come back over remote access. It narrows, but doesn't close, a program's chance: one that writes
// OSC 52 over and over still lands a copy just after a click or key, so each click or key lets one copy through.
export const ASKED_MS = 3000;

// writeOnlyClipboard is the clipboard addon's provider for the browser terminal. With tmux's mouse on, a drag in
// a pane whose app doesn't track the mouse (a shell) is tmux's own selection: on release tmux copies it and sends it to
// the terminal as OSC 52, and this puts it on the system clipboard, as Claude Code's own copy does in its windows.
// - Only a copy the user asked for: asked() says whether they clicked or typed in this terminal in the last ASKED_MS
//   (a drag's release, a copy-mode key) and, saying yes, uses that click or key up. A program in a job's pane (code
//   from the job's repo) can't set the clipboard on its own while the console has focus, for a paste to run something
//   else than what was copied.
// - Writes only: an app in the pane never reads the user's clipboard, so a query (OSC 52 ; c ; ?) gets nothing back.
// - Any selection is the clipboard: tmux sends an empty one (xterm's default, s 0), and a browser has no other.
// - A write the browser refuses (no permission, the page not focused, Safari wanting a click, no clipboard on a page
//   that isn't a secure context) is dropped: the terminal goes on as before.
// - onWrite hears how each write it attempts went, once the browser has said: the text now on the clipboard, or null for
//   a refused one. A copy it doesn't attempt is none of its business.
export function writeOnlyClipboard(asked: () => boolean, onWrite: (copied: string | null) => void): IClipboardProvider {
  return {
    readText: () => "",
    writeText: async (_selection, text) => {
      if (!text || !asked()) return; // invalid base64 decodes to nothing: never wipe the clipboard for it
      try {
        await navigator.clipboard.writeText(text); // throws too where the page has no clipboard
      } catch {
        onWrite(null);
        return;
      }
      onWrite(text);
    },
  };
}

// copyNoticeText is what a shell's terminal says of a write (onWrite's copied). It counts characters as the user sees
// them: an emoji or an accented letter is one, however many code points it is made of, and so is a newline.
// A browser without Intl.Segmenter (Firefox before 125) counts code points instead.
export function copyNoticeText(copied: string | null): string {
  if (copied === null) return "Couldn't copy: the browser refused";
  const n = [...("Segmenter" in Intl ? new Intl.Segmenter().segment(copied) : copied)].length;
  return `Copied ${n} ${n === 1 ? "character" : "characters"} to clipboard`;
}
