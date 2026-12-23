import { type KeyboardEvent, type MouseEvent, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { IMAGE_TYPES } from "./terminalImages";

// Typing into a live terminal from a touch screen. A phone's on-screen keyboard has no Esc, Tab, Ctrl or arrow
// keys, which Claude's prompts need, and its autocorrect and predictive text fight xterm.js's hidden input. So under the
// terminal a touch screen gets a key bar with those keys and a compose box, a native text field whose text goes to the
// session on Send. The compose box keeps the keyboard's autocorrect and suggestions, since nothing is sent until Send. Both sit at the bottom of the terminal's column, so inside a window fitted above the on-screen
// keyboard (keyboardFit.ts) they sit just above it.

// TerminalInput is how they reach the terminal from outside xterm: send writes bytes to the session as if typed, and
// says whether it could (not while the connection is down); modes is what the app in it has asked xterm for.
export type TerminalInput = {
  send(data: string): boolean;
  modes(): { applicationCursorKeysMode: boolean; bracketedPasteMode: boolean };
};

const COARSE = "(pointer: coarse)";

// useCoarsePointer says whether the main pointer is a finger, following it as it changes.
export function useCoarsePointer(): boolean {
  return useSyncExternalStore(
    (changed) => {
      const mq = window.matchMedia?.(COARSE);
      mq?.addEventListener("change", changed);
      return () => mq?.removeEventListener("change", changed);
    },
    () => window.matchMedia?.(COARSE).matches ?? false,
  );
}

// The arrows' last byte: sent after ESC [ normally, or ESC O in application cursor mode, as xterm does.
const ARROWS = { Up: "A", Down: "B", Right: "C", Left: "D" } as const;
type Arrow = keyof typeof ARROWS;

const KEYS: { name: string; label: string; bytes: string | Arrow }[] = [
  { name: "Esc", label: "Esc", bytes: "\x1b" },
  { name: "Tab", label: "Tab", bytes: "\t" },
  { name: "Shift+Tab", label: "⇧Tab", bytes: "\x1b[Z" },
  { name: "Ctrl+C", label: "^C", bytes: "\x03" },
  { name: "Up", label: "↑", bytes: "Up" },
  { name: "Down", label: "↓", bytes: "Down" },
  { name: "Left", label: "←", bytes: "Left" },
  { name: "Right", label: "→", bytes: "Right" },
];

// Shift+Enter as Claude Code reads it, a new line in its prompt rather than a submit: ESC CR, what its /terminal-setup
// binds Shift+Enter to. There is no Enter key: an empty Send is Enter, and so is the phone keyboard's own.
export const SHIFT_ENTER = "\x1b\r";

// withLineBreak is the compose box's text with a line break in place of the selection from start to end, and where
// the caret goes after it.
function withLineBreak(text: string, start: number, end: number): { text: string; caret: number } {
  return { text: `${text.slice(0, start)}\n${text.slice(end)}`, caret: start + 1 };
}

// keyBytes is what a key sends, the arrows in the cursor mode the app asked for.
export function keyBytes(bytes: string, appCursor: boolean): string {
  if (bytes in ARROWS) return (appCursor ? "\x1bO" : "\x1b[") + ARROWS[bytes as Arrow];
  return bytes;
}

// composedBytes is what Send sends: the text, its line breaks as Enter (as xterm pastes them), wrapped in a bracketed
// paste when it has more than one line and the app asked for that, then Enter.
export function composedBytes(text: string, bracketedPaste: boolean): string {
  if (!/\r|\n/.test(text)) return `${text}\r`;
  const lines = text.replace(/\r?\n/g, "\r");
  return (bracketedPaste ? `\x1b[200~${lines}\x1b[201~` : lines) + "\r";
}

// A tap's mousedown would take focus to the button and close the on-screen keyboard (or take it from xterm): it is
// prevented, so focus stays where it was.
const keepFocus = (e: MouseEvent) => e.preventDefault();

// onImages, in a window that takes images, is given those picked with the compose box's Add image button.
export function TouchKeys({ input, onImages }: { input: TerminalInput; onImages?: (files: File[]) => void }) {
  const picker = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const box = useRef<HTMLTextAreaElement>(null);
  // Where the caret goes once a line break the new-line key put in has rendered.
  const caret = useRef<number | null>(null);
  useLayoutEffect(() => {
    if (caret.current === null || !box.current) return;
    box.current.setSelectionRange(caret.current, caret.current);
    caret.current = null;
  }, [text]);
  // The new-line key (⇧⏎): a line break in the compose box while you type there, otherwise Shift+Enter to the session.
  const newLine = () => {
    const el = box.current;
    if (el && document.activeElement === el) {
      // Typed in as the browser would, so a word the keyboard is still composing (predictive text) is committed, not
      // clobbered, and undo works; set by hand only where the browser can't (execCommand is missing in jsdom).
      if (document.execCommand?.("insertText", false, "\n")) return;
      const next = withLineBreak(text, el.selectionStart, el.selectionEnd);
      caret.current = next.caret;
      setText(next.text);
      return;
    }
    input.send(SHIFT_ENTER);
  };
  const submit = () => {
    // Kept while the connection is down or an image is on its way, so what was typed isn't lost: Send again after it.
    if (input.send(composedBytes(text, input.modes().bracketedPasteMode))) setText("");
  };
  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
    e.preventDefault();
    submit();
  };
  return (
    <div className="terminal-touch">
      <div role="toolbar" aria-label="Terminal keys" className="terminal-keys">
        {KEYS.map((k) => (
          <button
            key={k.name}
            type="button"
            aria-label={k.name}
            tabIndex={-1}
            onMouseDown={keepFocus}
            onClick={() => input.send(keyBytes(k.bytes, input.modes().applicationCursorKeysMode))}
          >
            {k.label}
          </button>
        ))}
        <button type="button" aria-label="Shift+Enter" tabIndex={-1} onMouseDown={keepFocus} onClick={newLine}>
          ⇧⏎
        </button>
      </div>
      <form
        className="terminal-compose"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {onImages && (
          <>
            <input
              ref={picker}
              type="file"
              hidden
              multiple
              aria-label="Images to add"
              accept={IMAGE_TYPES.join(",")}
              onChange={(e) => {
                onImages([...(e.target.files ?? [])]);
                e.target.value = ""; // so the same image can be picked again
              }}
            />
            <button type="button" aria-label="Add image" onMouseDown={keepFocus} onClick={() => picker.current?.click()}>
              +
            </button>
          </>
        )}
        <textarea
          ref={box}
          aria-label="Type to the terminal"
          rows={1}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKeyDown}
          autoCorrect="on"
          autoCapitalize="off"
          spellCheck
          autoComplete="off"
          enterKeyHint="send"
          placeholder="Type, paste or dictate"
        />
        <button type="submit" onMouseDown={keepFocus}>
          Send
        </button>
      </form>
    </div>
  );
}
