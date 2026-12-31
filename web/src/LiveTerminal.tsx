import { ClipboardAddon } from "@xterm/addon-clipboard";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import "./fonts/symbols.css";
import { useContext, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { addImage } from "./api";
import { doubleSpace } from "./doubleSpace";
import { RefreshIcon } from "./Refresh";
import { statusWord } from "./statusWords";
import type { Outcome, TerminalProps } from "./Terminal";
import { ASKED_MS, copyNoticeText, writeOnlyClipboard } from "./terminalClipboard";
import { type Closed, connectTerminal, type Size } from "./terminalConnection";
import { filesPasted, isImage, NOT_AN_IMAGE, pastedPath } from "./terminalImages";
import { attachGestures, FONT_MIN, loadFontSize, saveFontSize } from "./terminalGestures";
import { afterFailedSetup, canReconnect, imagePlace, RECONNECT, targetKey } from "./terminalTarget";
import { TitleBar } from "./TitleBar";
import { SHIFT_ENTER, type TerminalInput, TouchKeys, useCoarsePointer } from "./TouchKeys";

// A job's session as a live terminal: the server's binary frames are the screen, and what is typed goes back as
// binary frames to the session's own pane. Written fresh after the console's TerminalPane (SOURCE.md), without its
// link handling. Its connection (terminalConnection.ts) keeps itself open, on the same screen. This is that screen: its
// font and size, copying, images, gestures, and what is said about it. Copying works two ways: what tmux copies
// (a drag in a shell, with tmux's mouse on) arrives as OSC 52 and goes on the clipboard (terminalClipboard.ts), and on a
// Mac, Option-drag makes xterm's own selection, which Cmd-C copies, whoever has the mouse.
const NOTICE_MS = 2000; // how long a copy's notice shows
const FAILED_MS = 8000; // and why an image couldn't be added
// The sizes internal/term's pty takes (minCols, maxCols, minRows, maxRows). The terminal is held to them, so the size
// it sends is always the size it draws, and tmux's lines land where it shows them. The font is made smaller for the
// least columns to fit (fitBox). A box too small for them even so (narrower than any phone) shows the terminal cut off,
// rather than drawn wrong.
const COLS = [40, 400] as const;
const ROWS = [8, 200] as const;
// What xterm sends by itself, not typed: focus reports, and its answers to what tmux asks when it attaches (device
// attributes, modes, positions, sizes, and DCS and OSC strings), as internal/term isReply knows them.
const REPLY = /^\x1b(?:\[(?:[IO]|[?>]?[\d;]*c|\??[\d;]*\$y|\??\d+;\d+R|\d*n|[\d;]+t)|[\]P][^\x1b\x07]*(?:\x07|\x1b\\))$/;
const within = (n: number, [lo, hi]: readonly [number, number]) => Math.min(Math.max(n, lo), hi);

// Prompts like oh-my-posh and starship draw their icons from a Nerd Font's private-use glyphs, which plain monospace
// fonts lack (they show as boxes). The page can't read the user's own terminal font, so it tries the common Nerd Fonts
// first (the Mono variants, whose icons keep one cell's width). A device with none of them, as every phone, gets the
// icons from the font the console serves (fonts/symbols.css), and the letters from the console's own monospace stack.
const TERMINAL_FONTS = [
  '"FiraCode Nerd Font Mono"',
  '"CaskaydiaCove Nerd Font Mono"',
  '"JetBrainsMono Nerd Font Mono"',
  '"MesloLGS Nerd Font Mono"',
  '"MesloLGS NF"',
  '"Hack Nerd Font Mono"',
  '"Symbols Nerd Font Mono"',
  '"Code Factory Symbols"',
  "ui-monospace",
  "SFMono-Regular",
  "Menlo",
  "Consolas",
  "monospace",
].join(", ");

// LiveTerminal is the live terminal itself, its connection open while it is mounted. The page shows it through
// JobTerminal (Terminal.tsx), which downloads this module when a terminal first opens: a static import of it anywhere else would
// put xterm back in the console's first load.
// It never takes the keyboard by itself (a job starting mustn't interrupt your typing): a focusTick above 0 is a
// request from the page for the keyboard, which it takes (on a change, or on mounting with one pending) and then
// reports with onFocused, so the page drops the request and a later mount (a remount crossing the narrow breakpoint)
// doesn't take it again. onEnded is called once its session has ended. target says what it is connected to
// (terminalTarget.ts): the terminal is built again only when that means another terminal.
// A terminal has one size, on however many screens it shows, and the screen in use sets it (internal/term sizes). So
// the terminal says which it is: in use (take) when opened by hand (focusTick, or fullScreen), tapped or focused, or
// back in view with fullScreen; in the background when it shows by itself, connects again by itself, or its box changes
// size. The server takes any input as use.
export function LiveTerminal({
  target,
  name,
  outcome,
  focusTick = 0,
  onFocused,
  fullScreen = false,
  onEnded,
  copyNotice = false,
  claude = false,
}: TerminalProps) {
  const connectedTo = targetKey(target); // what the effects below depend on, as target can be new at each render
  const box = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const endedRef = useRef(onEnded);
  endedRef.current = onEnded;
  const focusedRef = useRef(onFocused);
  focusedRef.current = onFocused;
  const fullRef = useRef(fullScreen);
  fullRef.current = fullScreen;
  const takeRef = useRef<() => void>(() => {}); // the terminal is in use here: it takes the size
  const noticeRef = useRef(copyNotice); // a ref, so a change of it never rebuilds the terminal
  noticeRef.current = copyNotice;
  const [closed, setClosed] = useState<Closed | null>(null);
  // The reconnect button, in its window's title bar while disconnected; trying is while it connects again, asked to or not.
  const [trying, setTrying] = useState(false);
  const titleBar = useContext(TitleBar);
  const reconnectButton = useRef<HTMLButtonElement>(null);
  const reconnectRef = useRef<() => void>(() => {});
  // What the last copy came to, while its notice shows. n tells one copy from the next with the same words, so a screen
  // reader hears both.
  const [notice, setNotice] = useState<{ n: number; text: string } | null>(null);
  // How adding an image is going, or why it failed, in the copy notice's place. Only a Claude window code-factory opened
  // takes images (addImages): pasted, dropped, or picked with the compose box's button. Each goes to the session's machine
  // and its path there into the prompt, where Claude Code makes it an attached image.
  const [imageNote, setImageNote] = useState<string | null>(null);
  const imageTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const takesImages = claude && imagePlace(target) !== null;
  const addImages = useRef<(files: File[]) => void>(() => {});
  // While images are on their way, Enter and Send do nothing (what is typed stays), so the prompt isn't sent without them.
  const adding = useRef(false);
  // pasteImage pastes an image's path, only over a connection known to be alive. "wait" is not now: imagesReady is
  // called once it can be tried again, and when it never will be ("never").
  const pasteImage = useRef<(d: string) => "pasted" | "wait" | "never">(() => "never");
  const imagesReady = useRef<() => void>(() => {});
  // Whether tmux's copy mode is on in the pane (the server's mode frames): a swipe scrolled back through its history
  // (terminalGestures.ts). leaveCopyMode takes it back to the live screen: Back to live calls it, and anything that
  // sends what you write (a compose box) should call it first, as tmux reads keys in copy mode as its own commands.
  // A worker's terminal sends no mode frames, so having scrolled back counts as in copy mode too, for leaving. A lost
  // connection leaves scrolledBack as it is: the pane may still be in copy mode, so what is sent next leaves it first.
  const [inMode, setInMode] = useState(false);
  const inModeRef = useRef(false);
  const scrolledBack = useRef(false);
  const leaveCopyMode = useRef<() => void>(() => {});
  // send writes bytes to the session as if typed, for input from outside xterm (TouchKeys); set while connected. What
  // the key bar or compose box sends leaves copy mode first, so it reaches the session, not tmux's history.
  const sendRef = useRef<(data: string) => boolean>(() => false);
  const coarse = useCoarsePointer();
  const coarseRef = useRef(coarse);
  coarseRef.current = coarse;
  const fullStopRef = useRef(false); // whether two quick spaces type a full stop; a ref, as noticeRef is
  fullStopRef.current = claude && coarse;
  const [input] = useState<TerminalInput>(() => ({
    send: (d) => {
      if (adding.current && d.endsWith("\r") && d !== SHIFT_ENTER) return false;
      leaveCopyMode.current();
      return sendRef.current(d);
    },
    modes: () => termRef.current?.modes ?? { applicationCursorKeysMode: false },
  }));

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    // The font size kept on this device, which only a pinch changes. The size drawn, term.options.fontSize, can be
    // smaller (fitBox).
    let keptFont = loadFontSize();
    const drawnFont = () => term.options.fontSize ?? keptFont;
    const term = new Terminal({
      convertEol: false,
      cursorBlink: true,
      fontSize: keptFont,
      fontFamily: TERMINAL_FONTS,
      macOptionClickForcesSelection: true,
      // With Option-click now xterm's own, a quick Option-click would otherwise send the app arrow keys to move its
      // cursor there (recalling history in a shell or Claude Code) instead of the click tmux used to get.
      altClickMovesCursor: false,
    });
    termRef.current = term;
    const fit = new FitAddon();
    term.loadAddon(fit);
    // A copy is put on the clipboard only just after a click or key in this terminal (terminalClipboard.ts), its key
    // bar included (a copy-mode key on a phone), and only one copy per click or key. Caught on the way down, before
    // xterm handles (and may stop) the event. A drag that starts in the terminal counts wherever it is let go: tmux
    // copies it then, even released outside the window.
    const zone = el.parentElement ?? el;
    let lastAsked = -Infinity;
    const asked = () => {
      lastAsked = performance.now();
    };
    const mayCopy = () => {
      const ok = performance.now() - lastAsked < ASKED_MS;
      if (ok) lastAsked = -Infinity;
      return ok;
    };
    let pressed = false;
    const press = () => {
      pressed = true;
    };
    const release = () => {
      if (pressed) asked();
      pressed = false;
    };
    zone.addEventListener("pointerdown", press, true);
    window.addEventListener("pointerup", release, true);
    zone.addEventListener("keydown", asked, true);
    let gone = false; // a write can end after the terminal has closed
    let noticeTimer: ReturnType<typeof setTimeout> | undefined;
    const onWrite = (copied: string | null) => {
      if (!noticeRef.current || gone) return;
      setNotice((last) => ({ n: (last?.n ?? 0) + 1, text: copyNoticeText(copied) }));
      clearTimeout(noticeTimer);
      noticeTimer = setTimeout(() => setNotice(null), NOTICE_MS);
    };
    term.loadAddon(new ClipboardAddon(undefined, writeOnlyClipboard(mayCopy, onWrite)));
    term.open(el);
    // A phone's autocorrect and predictive text would rewrite what is typed into xterm's hidden input.
    const helper = term.textarea;
    helper?.setAttribute("autocorrect", "off");
    helper?.setAttribute("autocapitalize", "off");
    helper?.setAttribute("spellcheck", "false");
    // Fitted to its box, within the sizes the server takes: at the kept font size, or the largest at which the least
    // columns fit. xterm measures a new font size at once, and only the size settled on is drawn and sent. Before it is
    // laid out, the server's size stands.
    const fitBox = () => {
      try {
        term.options.fontSize = keptFont;
        let d = fit.proposeDimensions();
        while (d && d.cols < COLS[0] && drawnFont() > FONT_MIN) {
          term.options.fontSize = drawnFont() - 1;
          d = fit.proposeDimensions();
        }
        if (d && d.cols > 0 && d.rows > 0) term.resize(within(d.cols, COLS), within(d.rows, ROWS));
      } catch {
        /* not laid out yet */
      }
    };
    fitBox();
    // xterm keeps the width it measured for each character, so icons drawn before the served font arrived would stay out
    // of line. It measures and draws again only when a font option changes: to the same list, longer by a font it already
    // ends with, and back. The console serves no other font, so any that loads is this one. One that fails to load changes
    // nothing here.
    const fonts = document.fonts as FontFaceSet | undefined; // jsdom has none
    const fontLoaded = () => {
      term.options.fontFamily = `${TERMINAL_FONTS}, monospace`;
      term.options.fontFamily = TERMINAL_FONTS;
    };
    fonts?.addEventListener("loadingdone", fontLoaded);
    const showMode = (on: boolean) => {
      inModeRef.current = on;
      setInMode(on);
    };
    // Nothing of another target's terminal, which this one may take the place of.
    showMode(false);
    scrolledBack.current = false;
    setClosed(null);
    setTrying(false);
    // In use here, it sends its size again, unchanged too: another screen may have had the terminal meanwhile.
    const take = () => {
      fitBox();
      connection.inUse(sizeOf(term));
    };
    takeRef.current = take;
    // Listened for before the connection does, which checks itself on the same event: a terminal in use is sent as such
    // first, and one that then connects again asks for the size as the one in use.
    const shown = () => {
      if (document.visibilityState !== "visible") return;
      if (fullRef.current) take();
      else fitBox();
    };
    document.addEventListener("visibilitychange", shown);
    // Opened by hand, it is in use from the start; not full screen in a page that loads out of view, as a hidden tab does
    // again after an update.
    const using = focusTick > 0 || (fullRef.current && document.visibilityState !== "hidden");
    const connection = connectTerminal(target, sizeOf(term), using, {
      screen: (bytes) => term.write(bytes),
      copyMode: (on) => {
        if (!on) scrolledBack.current = false;
        showMode(on);
      },
      trying: setTrying,
      closed: (how) => {
        // The button goes once connected. If it has the keyboard, the terminal takes it, except on a touch screen, where
        // that would bring up the on-screen keyboard.
        const button = reconnectButton.current;
        if (!how && button && button === document.activeElement && !coarseRef.current) term.focus();
        setClosed(how);
        if (how) showMode(false); // until the server says again
        if (how?.how === "ended") endedRef.current?.();
      },
      ready: () => imagesReady.current(),
    });
    reconnectRef.current = () => {
      fitBox();
      connection.reconnect(sizeOf(term));
    };
    const send = (d: string) => {
      const sent = connection.type(d);
      if (!sent) spaces.reset();
      return sent;
    };
    const spaces = doubleSpace();
    sendRef.current = (d) => {
      spaces.reset();
      return send(d);
    };
    pasteImage.current = (d) => {
      const standing = connection.standing();
      if (standing === "over") return "never";
      if (standing !== "alive") return "wait";
      leaveCopyMode.current();
      return sendRef.current(d) ? "pasted" : "wait";
    };
    // Typed into xterm (a phone's own keyboard) after a swipe scrolled back: copy mode is left first, as for the key
    // bar, or tmux would read the keys as its own commands. Not for what xterm sends by itself (REPLY): a tap's focus
    // report, or its answers to tmux on connecting again, which would lose your place in the history.
    const typed = term.onData((d) => {
      if (adding.current && d === "\r") return;
      if (scrolledBack.current && !REPLY.test(d)) leaveCopyMode.current();
      send(fullStopRef.current ? spaces.typed(d) : d);
    });
    leaveCopyMode.current = () => {
      const standing = connection.standing();
      if (standing === "away" || standing === "over") return; // still to leave once it is back
      if (inModeRef.current || scrolledBack.current) connection.send({ type: "leave" });
      scrolledBack.current = false;
    };
    const resized = term.onResize(({ cols, rows }) => connection.resized({ cols, rows }));
    // Fitted again whenever its box changes size: its window resized, snapped or maximized, or the browser's.
    const refit = () => fitBox();
    const ro = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(refit);
    ro?.observe(el);
    window.addEventListener("resize", refit);
    const detachGestures = attachGestures(el, {
      scroll: (lines) => {
        if (lines > 0) scrolledBack.current = true;
        connection.send({ type: "scroll", lines });
      },
      fontSize: drawnFont,
      setFontSize: (n) => {
        const kept = keptFont;
        const drawn = drawnFont();
        keptFont = n;
        refit();
        // The size it came to is kept. Already at the largest that fits, nothing changed: a larger one kept stands.
        if (drawnFont() === drawn) keptFont = kept;
        else saveFontSize((keptFont = drawnFont()));
      },
      lineHeight: () =>
        el.clientHeight > 0 && term.rows > 0 ? el.clientHeight / term.rows : drawnFont() + 2,
    });
    // A browser window or tab left with the focus in the terminal gives it back when it is next in front: that is the page
    // coming back, not the terminal taking the focus.
    let kept = false;
    const focusOut = (e: FocusEvent) => {
      kept = document.activeElement === e.target;
    };
    const focusIn = () => {
      if (!kept) take();
      kept = false;
    };
    el.addEventListener("focusin", focusIn);
    el.addEventListener("focusout", focusOut);
    el.addEventListener("pointerdown", take, true);
    return () => {
      detachGestures();
      fonts?.removeEventListener("loadingdone", fontLoaded);
      leaveCopyMode.current = () => {};
      ro?.disconnect();
      window.removeEventListener("resize", refit);
      document.removeEventListener("visibilitychange", shown);
      el.removeEventListener("focusin", focusIn);
      el.removeEventListener("focusout", focusOut);
      el.removeEventListener("pointerdown", take, true);
      takeRef.current = () => {};
      reconnectRef.current = () => {};
      zone.removeEventListener("pointerdown", press, true);
      window.removeEventListener("pointerup", release, true);
      zone.removeEventListener("keydown", asked, true);
      termRef.current = null;
      sendRef.current = () => false;
      pasteImage.current = () => "never";
      gone = true;
      clearTimeout(noticeTimer);
      setNotice(null);
      typed.dispose();
      resized.dispose();
      connection.close();
      term.dispose();
    };
  }, [connectedTo]);

  useEffect(() => {
    const zone = box.current?.parentElement;
    const place = imagePlace(target);
    if (!zone || !place || !takesImages) return;
    let gone = false;
    let last = Promise.resolve(); // one image at a time, in the order they came
    let left = 0; // the batches not done yet
    let wake = () => {};
    imagesReady.current = () => wake();
    // Pasted once the terminal is connected, if it is reconnecting: the image is on the machine already. False when it
    // never will be.
    const pasteOnce = async (path: string) => {
      for (;;) {
        const did = gone ? "never" : pasteImage.current(pastedPath(path));
        if (did !== "wait") return did === "pasted";
        await new Promise<void>((r) => (wake = r));
      }
    };
    const add = async (files: File[]) => {
      if (gone) return;
      clearTimeout(imageTimer.current);
      const images = files.filter(isImage);
      let failed: string | null = images.length < files.length ? NOT_AN_IMAGE : null; // the first failure, which a later image's success doesn't hide
      if (images.length > 0) setImageNote("Adding the image… You can send once it's in.");
      for (const file of images) {
        try {
          const path = await addImage(place, file);
          if (!(await pasteOnce(path))) failed ??= "the terminal isn't connected";
        } catch (e) {
          failed ??= e instanceof Error ? e.message : String(e);
        }
        if (gone) return;
      }
      setImageNote(failed && `Couldn't add ${files.length > 1 ? "every file" : "the image"}: ${failed}`);
      if (failed) imageTimer.current = setTimeout(() => setImageNote(null), FAILED_MS);
    };
    addImages.current = (files) => {
      if (files.length === 0) return;
      left++;
      adding.current = true;
      last = last
        .then(() => add(files))
        .finally(() => {
          left--;
          if (!gone) adding.current = left > 0;
        });
    };
    // Caught on the way down, before xterm or the compose box takes the paste as text.
    const paste = (e: ClipboardEvent) => {
      const files = filesPasted(e.clipboardData);
      if (files.length === 0) return;
      e.preventDefault();
      e.stopPropagation();
      addImages.current(files);
    };
    // A file dropped on a page otherwise opens in place of it.
    const over = (e: DragEvent) => {
      if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
    };
    const drop = (e: DragEvent) => {
      if (!e.dataTransfer?.types.includes("Files")) return;
      e.preventDefault();
      addImages.current([...e.dataTransfer.files]);
      termRef.current?.focus();
    };
    zone.addEventListener("paste", paste, true);
    zone.addEventListener("dragover", over);
    zone.addEventListener("drop", drop);
    return () => {
      gone = true;
      wake();
      adding.current = false;
      addImages.current = () => {};
      imagesReady.current = () => {};
      clearTimeout(imageTimer.current);
      setImageNote(null);
      zone.removeEventListener("paste", paste, true);
      zone.removeEventListener("dragover", over);
      zone.removeEventListener("drop", drop);
    };
  }, [connectedTo, takesImages, input]);

  useEffect(() => {
    if (fullScreen && document.visibilityState !== "hidden") takeRef.current(); // hidden, once it is back in view
  }, [fullScreen]);

  useEffect(() => {
    if (focusTick === 0 || !termRef.current) return;
    if (termRef.current.textarea === document.activeElement) takeRef.current(); // no focus to take, which would
    termRef.current.focus();
    focusedRef.current?.();
  }, [focusTick]);

  const canHelp = closed !== null && closed.how !== "ended" && closed.how !== "access" && canReconnect(target);
  return (
    <section aria-label={`Terminal: ${name}`} className="terminal">
      {canHelp &&
        titleBar &&
        createPortal(
          // Busy, it isn't disabled, which would drop the keyboard at each try: a click then does nothing (reconnect).
          <button
            ref={reconnectButton}
            type="button"
            className="icon-button refresh-button"
            aria-label={RECONNECT}
            title={trying ? "Reconnecting…" : RECONNECT}
            aria-disabled={trying || undefined}
            aria-busy={trying || undefined}
            onClick={() => reconnectRef.current()}
          >
            <RefreshIcon />
          </button>,
          titleBar,
        )}
      {closed && (
        <p role="status">
          {closed.how === "ended"
            ? endedText(outcome)
            : closed.how === "setup"
              ? `The terminal couldn't connect${closed.why ? ` (${closed.why})` : ""}: ${afterFailedSetup(target)}.`
              : closed.how === "unreachable"
                ? closed.why
                  ? `${closed.why.charAt(0).toUpperCase()}${closed.why.slice(1)}: the terminal keeps trying to connect.`
                  : "The worker can't be reached: the terminal connects again once it's back."
                : closed.how === "access"
                  ? "This device's access has ended, so the terminal closed. The session itself carries on."
                  : "The connection was lost: connecting again…"}
        </p>
      )}
      <div ref={box} className="terminal-screen" />
      {(copyNotice || takesImages) && (
        <div className="terminal-notice" aria-live="polite">
          {notice && <span key={notice.n}>{notice.text}</span>}
          {imageNote && <span>{imageNote}</span>}
        </div>
      )}
      {inMode && !closed && (
        <button type="button" className="terminal-live" onClick={() => leaveCopyMode.current()}>
          Back to live
        </button>
      )}
      {coarse && (!closed || closed.how === "lost" || closed.how === "unreachable") && (
        <TouchKeys input={input} onImages={takesImages ? (files) => addImages.current(files) : undefined} />
      )}
    </section>
  );
}

// endedText says the session has ended and, once the page has seen the job move on, how it ended and why.
function endedText(outcome?: Outcome): string {
  if (!outcome || outcome.live) return "The session has ended.";
  const why = outcome.error ? `: ${outcome.error}` : ".";
  return `The session has ended. The job is ${statusWord(outcome.status)}${why}`;
}

const sizeOf = ({ cols, rows }: Terminal): Size => ({ cols, rows });
