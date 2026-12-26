import { ClipboardAddon } from "@xterm/addon-clipboard";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useEffect, useRef, useState } from "react";
import { addImage } from "./api";
import { doubleSpace } from "./doubleSpace";
import { statusWord } from "./statusWords";
import { terminalSelection } from "./pressHold";
import { openBlankSocket, openFirstRunSocket, openTerminalSocket, openWindowSocket, terminalAccessEnded } from "./socket";
import type { Outcome, TerminalProps } from "./Terminal";
import { ASKED_MS, copyNoticeText, writeOnlyClipboard } from "./terminalClipboard";
import { filesPasted, isImage, NOT_AN_IMAGE, pastedPath } from "./terminalImages";
import { attachGestures, FONT_MIN, loadFontSize, saveFontSize } from "./terminalGestures";
import { SHIFT_ENTER, type TerminalInput, TouchKeys, useCoarsePointer } from "./TouchKeys";

// A job's session as a live terminal: the server's binary frames are the screen, and what is typed goes back as
// binary frames to the session's own pane. Written fresh after the console's TerminalPane (SOURCE.md), without its
// link handling. A lost connection (a phone that suspended the page, a network drop, a worker that can't be reached)
// connects again by itself, on the same screen. Copying works two ways: what tmux copies
// (a drag in a shell, with tmux's mouse on) arrives as OSC 52 and goes on the clipboard (terminalClipboard.ts), and on a
// Mac, Option-drag makes xterm's own selection, which Cmd-C copies, whoever has the mouse.
const ENDED = 4000; // internal/term CloseEnded: the session ended, and its window closes
const SETUP = 4001; // internal/term CloseSetup: the terminal couldn't be set up (the reason says why); the window stays
// internal/term CloseUnreachable: the job's worker can't be reached. Its session carries on there: the terminal
// connects again, as after a close with none of these codes, which is a lost connection.
const UNREACHABLE = 4002;
const ACCESS = 4003; // internal/term CloseAccess: this device's access ended (signed out, revoked); the session carries on
// Connecting again waits longer each time: RETRY_FIRST doubled, up to RETRY_LAST, started over once the screen is back.
const RETRY_FIRST = 2000;
const RETRY_LAST = 30000;
// How long a socket has to show it is alive once the page is back: with a frame (the answer to a ping), or, before its
// first screen, by opening or with a frame. On a worker that can take several seconds: the server opens the socket
// before it attaches, and answers no ping until it has.
const ALIVE_MS = 5000;
const CONNECTING_MS = 15000;
// How long any socket has to open, and then to send its first screen, before the terminal gives it up and tries again:
// on a network that drops everything, a
// browser can take minutes to say so. Longer than the server takes to say a worker can't be reached (internal/tmux
// remoteLimit), which it does before it opens the socket.
const OPEN_MS = 30000;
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
// first (the Mono variants, whose icons keep one cell's width) and falls back to the console's own monospace stack.
const TERMINAL_FONTS = [
  '"FiraCode Nerd Font Mono"',
  '"CaskaydiaCove Nerd Font Mono"',
  '"JetBrainsMono Nerd Font Mono"',
  '"MesloLGS Nerd Font Mono"',
  '"MesloLGS NF"',
  '"Hack Nerd Font Mono"',
  '"Symbols Nerd Font Mono"',
  "ui-monospace",
  "SFMono-Regular",
  "Menlo",
  "Consolas",
  "monospace",
].join(", ");

// LiveTerminal is the live terminal itself, its socket open while it is mounted. The page shows it through JobTerminal
// (Terminal.tsx), which downloads this module when a terminal first opens: a static import of it anywhere else would
// put xterm back in the console's first load.
// It never takes the keyboard by itself (a job starting mustn't interrupt your typing): a focusTick above 0 is a
// request from the page for the keyboard, which it takes (on a change, or on mounting with one pending) and then
// reports with onFocused, so the page drops the request and a later mount (a remount crossing the narrow breakpoint)
// doesn't take it again. onEnded is called once its session has ended. With tmuxWindow, it is that tmux window's terminal
// instead (one code-factory doesn't own), and jobId is only its key; with blankTerminal, that blank terminal's (its id); with
// firstRun, claude on a worker for an account's first-run setup (jobId its key), which starts anew when it connects again.
// A terminal has one size, on however many screens it shows, and the screen in use sets it (internal/term sizes). So
// the terminal says which it is: in use (take) when opened by hand (focusTick, or fullScreen), tapped or focused, or
// back in view with fullScreen; in the background when it shows by itself, connects again by itself, or its box changes
// size. The server takes any input as use.
export function LiveTerminal({
  jobId,
  name,
  outcome,
  focusTick = 0,
  onFocused,
  fullScreen = false,
  onEnded,
  tmuxWindow,
  tmuxWorker,
  blankTerminal,
  firstRun,
  copyNotice = false,
  claude = false,
}: TerminalProps) {
  const firstRunWorker = firstRun?.worker;
  const firstRunDir = firstRun?.dir ?? "";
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
  const [closed, setClosed] = useState<{ how: "ended" | "setup" | "lost" | "unreachable" | "access"; why?: string } | null>(null);
  // What the last copy came to, while its notice shows. n tells one copy from the next with the same words, so a screen
  // reader hears both.
  const [notice, setNotice] = useState<{ n: number; text: string } | null>(null);
  // How adding an image is going, or why it failed, in the copy notice's place. Only a Claude window code-factory opened
  // takes images (addImages): pasted, dropped, or picked with the compose box's button. Each goes to the session's machine
  // and its path there into the prompt, where Claude Code makes it an attached image.
  const [imageNote, setImageNote] = useState<string | null>(null);
  const imageTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const takesImages = claude && !tmuxWindow;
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
  // A worker's terminal sends no mode frames, so having scrolled back counts as in copy mode too, for leaving.
  const [inMode, setInMode] = useState(false);
  const inModeRef = useRef(false);
  const scrolledBack = useRef(false);
  const leaveCopyMode = useRef<() => void>(() => {});
  // send writes bytes to the session as if typed, for input from outside xterm (TouchKeys); set while connected. What
  // the key bar or compose box sends leaves copy mode first, so it reaches the session, not tmux's history.
  const sendRef = useRef<(data: string) => boolean>(() => false);
  const coarse = useCoarsePointer();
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
    let server: string | undefined; // the tmux server a window's terminal is on, once it has said (its server frame)
    // In use here since the server was last heard from: if the socket turns out dead, the next one takes the size.
    // Opened by hand, it is in use from the start; not full screen in a page that loads out of view, as a hidden tab does
    // again after an update.
    let using = focusTick > 0 || (fullRef.current && document.visibilityState !== "hidden");
    const open = () => {
      const at = { cols: term.cols, rows: term.rows, background: !using };
      if (firstRunWorker !== undefined) return openFirstRunSocket(firstRunWorker, firstRunDir, at);
      if (blankTerminal) return openBlankSocket(blankTerminal, at);
      if (tmuxWindow) return openWindowSocket(tmuxWindow, at, tmuxWorker, server);
      return openTerminalSocket(jobId, at);
    };
    // The socket in use, or null while disconnected: waiting to connect again, or for good (final). Events of any other
    // socket are late ones, and change nothing.
    let socket: WebSocket | null = null;
    let final = false; // the session or this device's access ended, or the terminal couldn't be set up
    let away = false; // from a lost connection until the screen is back: what is typed meanwhile is dropped
    let retry: ReturnType<typeof setTimeout> | undefined;
    let alive: ReturnType<typeof setTimeout> | undefined;
    let checking = false; // the page is back, and the socket hasn't shown yet that it is alive (wake)
    let drawn = false; // whether the socket in use has sent its screen
    let wait = RETRY_FIRST;
    let attempt = 0; // the latest reconnect: one that was overtaken while it asked about access opens nothing
    const isOpen = (s: WebSocket | null) => s?.readyState === WebSocket.OPEN;
    const connected = () => !away && isOpen(socket);
    const connect = () => {
      const s = open();
      socket = s;
      drawn = false;
      s.binaryType = "arraybuffer";
      // Resized (a phone turned, its keyboard gone) or used while it connected, which couldn't be sent then.
      const { cols, rows } = term;
      const used = using;
      s.onopen = () => {
        if (s !== socket) return;
        expectScreen(s);
        if (using && !used) sendSize(term, false);
        else if (term.cols !== cols || term.rows !== rows) sendSize(term, true);
      };
      // A pane scrolled back before the socket dropped may still be in copy mode (a worker's sends no mode frame to
      // say so): scrolledBack is kept, so what is sent next still leaves it first.
      inModeRef.current = false;
      setInMode(false);
      s.onmessage = (e: MessageEvent) => {
        if (s !== socket) return;
        const checked = drawn || typeof e.data !== "string";
        if (checked) {
          clearTimeout(alive);
          checking = false;
          using = false;
        }
        // Text frames: {"type":"mode"} says whether copy mode is on ({"type":"pong"} needs nothing); the rest is the
        // screen.
        if (typeof e.data === "string") {
          const m = parseFrame(e.data);
          if (m?.type === "mode") {
            inModeRef.current = m.in_mode === true;
            if (!inModeRef.current) scrolledBack.current = false;
            setInMode(inModeRef.current);
          } else if (m?.type === "server") server = m.server;
        } else {
          wait = RETRY_FIRST;
          away = false;
          drawn = true;
          setClosed(null);
          term.write(new Uint8Array(e.data as ArrayBuffer));
        }
        if (checked) imagesReady.current();
      };
      s.onclose = (e: CloseEvent) => {
        if (s !== socket) return;
        if (e.code === ENDED) {
          finish({ how: "ended" });
          endedRef.current?.();
        } else if (e.code === ACCESS) finish({ how: "access" });
        else if (e.code === SETUP) finish({ how: "setup", why: e.reason });
        else retryLater(e.code === UNREACHABLE ? "unreachable" : "lost");
      };
      expectScreen(s);
    };
    const expectScreen = (s: WebSocket) => {
      clearTimeout(alive);
      alive = setTimeout(() => {
        // Hidden, it is left to wake.
        if (s !== socket || document.visibilityState === "hidden") return;
        retryLater("lost");
        s.close();
      }, OPEN_MS);
    };
    const retryLater = (how: "lost" | "unreachable") => {
      disconnect(how);
      retry = setTimeout(reconnect, wait);
      wait = Math.min(2 * wait, RETRY_LAST);
    };
    const finish = (how: { how: "ended" | "setup" | "access"; why?: string }) => {
      final = true;
      socket = null;
      clearTimeout(alive);
      setClosed(how);
      imagesReady.current();
    };
    const disconnect = (how: "lost" | "unreachable") => {
      socket = null;
      away = true;
      checking = false;
      clearTimeout(alive);
      setClosed({ how });
    };
    // reconnect opens a new socket, unless this device's access has ended. Not while the page is hidden: wake does it
    // once the page is back.
    const reconnect = () => {
      clearTimeout(retry);
      if (document.visibilityState === "hidden") return;
      const n = ++attempt;
      void terminalAccessEnded().then((ended) => {
        if (n !== attempt || document.visibilityState === "hidden") return;
        if (ended) finish({ how: "access" });
        else connect();
      });
    };
    // wake is the page back in view, or the browser back online: a terminal that is disconnected connects at once, and
    // one whose socket reads as open has to show that it is, since a phone that slept isn't told of a dead connection.
    const wake = () => {
      if (final || document.visibilityState === "hidden") return;
      if (!socket) {
        wait = RETRY_FIRST;
        reconnect();
        return;
      }
      const s = socket;
      const opened = isOpen(s);
      checking = true;
      if (opened) sendText({ type: "ping" });
      clearTimeout(alive);
      alive = setTimeout(
        () => {
          if (s !== socket || document.visibilityState === "hidden") return;
          disconnect("lost");
          s.close();
          wait = RETRY_FIRST;
          reconnect();
        },
        opened && drawn ? ALIVE_MS : CONNECTING_MS,
      );
    };
    connect();
    const enc = new TextEncoder();
    const send = (d: string) => {
      if (!socket || !connected()) {
        spaces.reset();
        return false;
      }
      socket.send(enc.encode(d));
      return true;
    };
    const spaces = doubleSpace();
    sendRef.current = (d) => {
      spaces.reset();
      return send(d);
    };
    pasteImage.current = (d) => {
      if (final) return "never";
      if (checking || !connected()) return "wait";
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
    const sendText = (m: object) => {
      if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify(m));
    };
    leaveCopyMode.current = () => {
      if (!connected()) return; // still to leave once it is back
      if (inModeRef.current || scrolledBack.current) sendText({ type: "leave" });
      scrolledBack.current = false;
    };
    const sendSize = ({ cols, rows }: { cols: number; rows: number }, background: boolean) =>
      sendText({ type: "resize", cols, rows, ...(background && { background }) });
    const resized = term.onResize((size) => sendSize(size, true));
    const selecting = term.onSelectionChange(() => terminalSelection(term.hasSelection()));
    // Fitted again whenever its box changes size: its window resized, snapped or maximized, or the browser's.
    const refit = () => fitBox();
    const ro = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(refit);
    ro?.observe(el);
    window.addEventListener("resize", refit);
    const detachGestures = attachGestures(el, {
      scroll: (lines) => {
        if (lines > 0) scrolledBack.current = true;
        sendText({ type: "scroll", lines });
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
    // In use here, it sends its size again, unchanged too: another screen may have had the terminal meanwhile.
    const take = () => {
      fitBox();
      using = true;
      sendSize(term, false);
    };
    takeRef.current = take;
    const shown = () => {
      if (document.visibilityState !== "visible") return;
      if (fullRef.current) take();
      else fitBox();
      wake();
    };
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
    document.addEventListener("visibilitychange", shown);
    window.addEventListener("online", wake);
    el.addEventListener("focusin", focusIn);
    el.addEventListener("focusout", focusOut);
    el.addEventListener("pointerdown", take, true);
    return () => {
      detachGestures();
      leaveCopyMode.current = () => {};
      ro?.disconnect();
      window.removeEventListener("resize", refit);
      document.removeEventListener("visibilitychange", shown);
      window.removeEventListener("online", wake);
      el.removeEventListener("focusin", focusIn);
      el.removeEventListener("focusout", focusOut);
      el.removeEventListener("pointerdown", take, true);
      takeRef.current = () => {};
      zone.removeEventListener("pointerdown", press, true);
      window.removeEventListener("pointerup", release, true);
      zone.removeEventListener("keydown", asked, true);
      termRef.current = null;
      sendRef.current = () => false;
      pasteImage.current = () => "never";
      clearTimeout(retry);
      clearTimeout(alive);
      attempt++;
      gone = true;
      clearTimeout(noticeTimer);
      setNotice(null);
      typed.dispose();
      resized.dispose();
      selecting.dispose();
      if (term.hasSelection()) terminalSelection(false);
      const last = socket;
      socket = null;
      last?.close();
      term.dispose();
    };
  }, [jobId, tmuxWindow, tmuxWorker, blankTerminal, firstRunWorker, firstRunDir]);

  useEffect(() => {
    const zone = box.current?.parentElement;
    if (!zone || !takesImages) return;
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
          const path = await addImage(blankTerminal ? { terminal: blankTerminal } : { job: jobId }, file);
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
  }, [jobId, blankTerminal, takesImages, input]);

  useEffect(() => {
    if (fullScreen && document.visibilityState !== "hidden") takeRef.current(); // hidden, once it is back in view
  }, [fullScreen]);

  useEffect(() => {
    if (focusTick === 0 || !termRef.current) return;
    if (termRef.current.textarea === document.activeElement) takeRef.current(); // no focus to take, which would
    termRef.current.focus();
    focusedRef.current?.();
  }, [focusTick]);

  return (
    <section aria-label={`Terminal: ${name}`} className="terminal">
      {closed && (
        <p role="status">
          {closed.how === "ended"
            ? endedText(outcome)
            : closed.how === "setup"
              ? `The terminal couldn't connect${closed.why ? ` (${closed.why})` : ""}: ${firstRun ? "close it to try again" : "reload the page to connect again"}.`
              : closed.how === "unreachable"
                ? "The worker can't be reached: the terminal connects again once it's back."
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
      {inMode && (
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

// parseFrame is a text frame from the server, or null for one that isn't JSON.
function parseFrame(data: string): { type?: string; in_mode?: boolean; server?: string } | null {
  try {
    return JSON.parse(data) as { type?: string; in_mode?: boolean; server?: string };
  } catch {
    return null;
  }
}
