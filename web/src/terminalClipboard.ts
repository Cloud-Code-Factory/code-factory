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
//   that isn't a secure context) is dropped quietly: the terminal goes on as before.
export function writeOnlyClipboard(asked: () => boolean): IClipboardProvider {
  return {
    readText: () => "",
    writeText: async (_selection, text) => {
      if (!text || !asked()) return; // invalid base64 decodes to nothing: never wipe the clipboard for it
      try {
        await navigator.clipboard?.writeText(text);
      } catch {
        /* refused: the selection simply doesn't reach the clipboard */
      }
    },
  };
}
