import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { AccountEditing } from "./Accounts";
import {
  addAccount,
  addRepo,
  type BlankTerminal,
  createLabel,
  editAccount,
  editRepo,
  setDefaultModel,
  type Model,
  finishSetup,
  markGuideSeen,
  reloadConfig,
  type Job,
  type QueueItem,
  removeAccount,
  removeRepo,
  type RepoAdd,
  type RepoEdit,
  type RepoState,
  setAuto,
  type Setup,
  setPaused,
  skipItem,
  updateNow,
  openTerminal,
  startJob,
  startReview,
  startExplain,
  startTriage,
  unskipItem,
  type Window,
} from "./api";
import { AutoStatus, GlobalFinish, GlobalPause } from "./Auto";
import { CloningRepos, cloningIn } from "./cloning";
import { ConsoleProvider, useConsoleState } from "./consoleState";
import { RepoPanel } from "./RepoPanel";
import { RefreshButton } from "./Refresh";
import { loadState, SidePanel, type SideState } from "./SidePanel";
import { CanChooseFolder, NamesFolders } from "./FolderField";
import { AddRepo } from "./Repos";
import { ConfigProblem, SetupWizard } from "./Setup";
import { NoAnswer } from "./NoAnswer";
import { NeedsYouChip, waitKey } from "./NeedsYou";
import { statusWord } from "./statusWords";
import { type DeskItem, Desktop } from "./desktop/Desktop";
import type { Waiting } from "./desktop/WindowList";
import { frontWindow, type Layout, loadLayout, raised, saveLayout, withWindow } from "./desktop/layout";
import { isNarrow, useNarrow } from "./desktop/narrow";
import { type PhoneTab, PhoneTabs } from "./PhoneTabs";
import { GearIcon } from "./GearIcon";
import { HelpIcon } from "./HelpIcon";
import {
  behindFull,
  goDesktop,
  goFull,
  goSettings,
  leaveFull,
  parseFull,
  putListBehind,
  useFull,
  useGuide,
  useSettingsTab,
} from "./hash";
import { Guide } from "./Guide";
import { Overview } from "./overview/Overview";
import { HeaderCovered } from "./popover";
import { Settings } from "./Settings";
import { JobDetails, jobWindow, unownedKey, unownedWindow } from "./JobWindow";
import { blankKey, blankWindow, FinishedJobs, SkipCloseConfirm, TerminalDetails, TerminalsView } from "./Terminals";
import { takeToken } from "./token";
import { Modal } from "./Modal";
import { Passkeys, RemoteChip } from "./Remote";
import { TerminalAllowed } from "./Terminal";
import { useFavicon } from "./favicon";
import { MachineFigures } from "./Resources";
import { SlowMac } from "./SlowMac";
import { UpdateBanner, updateShown } from "./Update";
import { kindsOf, WorkerKinds } from "./MachineIcon";
import { browserPush } from "./webPush";
import { InstallBanner } from "./Install";
import { consoleLevel } from "./webInstall";

const FLASH_MS = 1800; // how long a window flashes when its job starts waiting on you

export function App() {
  // The token comes out of the address before the first look at the route the link may carry after it. On a phone a
  // window's route (a reload, a push notification's tap) gets the Windows list behind it, for Back to land on.
  useState(() => {
    takeToken();
    if (isNarrow()) putListBehind();
  });
  // A phone: the Overview, Repos and Windows tabs in place of the desktop and side panel. It opens on Overview, unless the
  // page loads at a window's route: that window is full screen with the Windows list behind it, for Back to land on.
  const narrow = useNarrow();
  const [passkeys, setPasskeys] = useState(false); // the Remote chip's Passkeys modal is open
  const [tab, setTab] = useState<PhoneTab>(() => (parseFull(window.location.hash) !== null ? "windows" : "overview"));
  // What the desktop's side panel shows: kept in this browser by the panel.
  const [side, setSide] = useState<SideState>(loadState);
  const { load, problem, actions } = useConsoleState();
  const { act, submit, setProblem, refresh } = actions;
  // The installed app's splash screen (splash.ts) is in the page from before this script ran, over everything but a
  // modal dialog; it goes for good, before the next paint, once there is anything else to show.
  const loading = load.kind === "loading";
  useLayoutEffect(() => {
    if (!loading) document.getElementById("splash")?.remove();
  }, [loading]);
  // The desktop's arrangement, kept in this browser; the job the address puts full window; the jobs whose session
  // ended (their window closes, the job stays listed); and the one pending request to give a window's terminal the
  // keyboard, which that terminal takes once and drops (a remount doesn't take the keyboard again).
  const [layout, setLayout] = useState(loadLayout);
  useEffect(() => saveLayout(layout), [layout]);
  const layoutRef = useRef(layout); // as it is now, for what runs once a call has answered
  layoutRef.current = layout;
  const full = useFull();
  const settingsTab = useSettingsTab();
  const settings = settingsTab !== null;
  const guideRoute = useGuide();
  // On the Mac's own console and at the Internet level the service worker is installed as the page loads (ADR 0008): it
  // says when the console can't be loaded as Code Factory isn't running, and at the Internet level it shows push
  // notifications and opens the console at a tap. Installing it asks for no permission. Never at the LAN level, which
  // has no secure context.
  const workerHere = load.kind === "ok" && consoleLevel(load.state.remote) !== "lan";
  useEffect(() => {
    if (workerHere && browserPush.canRegister()) browserPush.register().catch(() => {});
  }, [workerHere]);
  const [ended, setEnded] = useState<ReadonlySet<string>>(new Set());
  const [focusReq, setFocusReq] = useState<{
    key: string;
    tick: number;
  } | null>(null);
  const focusCount = useRef(0);
  const askFocus = (key: string) =>
    setFocusReq({ key, tick: ++focusCount.current });
  const focusOf = (key: string) => ({
    focusTick: focusReq?.key === key ? focusReq.tick : 0,
    onFocused: () => setFocusReq((r) => (r?.key === key ? null : r)),
    fullScreen: full === key,
  });
  // raise brings a window in front of the others and, asked to, gives its terminal the keyboard.
  // In Spotlight a window turning up goes behind the big one, unless it was opened by hand here: raised before the
  // desktop has given it a place, it is remembered as such (shownByHand).
  // A phone leaves what Spotlight arranged as it was: a window it had minimized, shown there, would be one too many.
  const shownByHand = useRef(new Set<string>());
  const inFront = (l: Layout, key: string) => (narrow && l.spotlight ? l : raised(l, key));
  const raise = (id: string, withKeyboard: boolean) => {
    shownByHand.current.add(id);
    setLayout((l) => inFront(l, id));
    if (withKeyboard) askFocus(id);
  };
  // The jobs and terminals that started waiting on you since the page last looked flash for a moment (not those already waiting
  // when the page opened).
  const waiting = useRef<ReadonlySet<string> | null>(null);
  const [flashing, setFlashing] = useState<ReadonlySet<string>>(new Set());
  const [flashes, setFlashes] = useState(0); // how many times something has started waiting since the page opened
  const flashTimers = useRef(new Set<number>());
  useEffect(() => {
    const timers = flashTimers.current;
    return () => timers.forEach((t) => window.clearTimeout(t));
  }, []);
  const needsYou = load.kind === "ok" ? (load.state.needsYou ?? []) : null;
  const needsKey = needsYou?.map(waitKey).join("\n");
  // whyOf is why a window waits on you, and what to know before answering, as Needs you says it: a phone's list row and
  // a full window's title bar show it.
  const whyOf = (key: string) => {
    const n = needsYou?.find((x) => waitKey(x) === key);
    return n ? { why: n.why, note: n.note } : {};
  };
  // The tab's icon carries how many things need you; while loading, without a token or on an error, it is plain.
  useFavicon(needsYou?.length ?? 0);
  useEffect(() => {
    if (!needsYou) return;
    const now = new Set(needsYou.map(waitKey));
    const fresh = waiting.current
      ? [...now].filter((id) => !waiting.current!.has(id))
      : [];
    waiting.current = now;
    if (fresh.length === 0) return;
    setFlashing((f) => new Set([...f, ...fresh]));
    setFlashes((n) => n + 1);
    // Not cleared by the next change: each flash ends on its own.
    const timer = window.setTimeout(() => {
      flashTimers.current.delete(timer);
      setFlashing((f) => new Set([...f].filter((id) => !fresh.includes(id))));
    }, FLASH_MS);
    flashTimers.current.add(timer);
    // needsKey stands for needsYou.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [needsKey]);
  // The tmux windows code-factory doesn't own: open ones on the desktop, the rest in the taskbar. One that's gone
  // is forgotten. When the server couldn't read tmux (null), the page keeps the windows it last had: a failed read
  // isn't every window gone.
  const lastUnowned = useRef<Window[] | null>(null);
  if (load.kind === "ok" && load.state.unknownWindows)
    lastUnowned.current = load.state.unknownWindows;
  const unowned = load.kind === "ok" ? lastUnowned.current : null;
  const unownedKeys = unowned?.map(unownedKey).join("\n");
  useEffect(() => {
    if (!unowned) return;
    const here = new Set(unowned.map(unownedKey));
    setLayout((l) =>
      l.opened.every((k) => here.has(k))
        ? l
        : { ...l, opened: l.opened.filter((k) => here.has(k)) },
    );
    // unownedKeys stands for unowned.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [unownedKeys]);
  const openWindow = (key: string) => {
    shownByHand.current.add(key);
    // One open before, whose place is kept (its tmux went without its X), comes back in front, shown.
    setLayout((l) => inFront(withWindow(l, key, false), key));
    askFocus(key);
  };
  const closeWindow = (key: string) =>
    setLayout((l) => {
      const { [key]: _gone, ...wins } = l.wins;
      return { ...l, wins, opened: l.opened.filter((k) => k !== key) };
    });
  // A job that ended has no window to keep closed: resumed, here or on another device, its window shows again.
  const endedNow = load.kind === "ok" ? load.state.jobs.filter((j) => !j.live && ended.has(j.id)).map((j) => j.id).join("\n") : "";
  useEffect(() => {
    if (endedNow === "") return;
    const over = endedNow.split("\n");
    setEnded((e) => new Set([...e].filter((id) => !over.includes(id))));
  }, [endedNow]);
  // The window full window: the one the address names, while it's on the desktop. An address left naming a window
  // that's gone (its job ended, or a reload after) puts nothing full window.
  const terminals = load.kind === "ok" ? load.state.terminals : [];
  const onDesk =
    load.kind === "ok"
      ? new Set([
          ...load.state.jobs
            .filter((j) => j.live && !ended.has(j.id))
            .map((j) => j.id),
          ...terminals.map(blankKey).filter((k) => !ended.has(k)),
          ...(unowned ?? [])
            .map(unownedKey)
            .filter((k) => layout.opened.includes(k)),
        ])
      : null;
  const fullOn = full && onDesk?.has(full) ? full : null;
  const front = frontWindow(layout, onDesk ?? [], fullOn);
  // A window the address puts full window (a notification's) is the big one in Spotlight, however full window is left; so is
  // one full screen on a phone-width screen that becomes wide.
  const { spotlight } = layout;
  useEffect(() => {
    if (fullOn !== null && spotlight && !narrow) raise(fullOn, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fullOn, narrow]);
  // A phone's window full screen covers the console's header, and the tab bar goes.
  const phoneFull = narrow && fullOn !== null;
  // The tab behind that window is the one Back lands on, however the window came to be there: its history entry says.
  useLayoutEffect(() => {
    if (phoneFull) setTab(behindFull());
  }, [phoneFull, fullOn]);
  // Where the tab that shows is scrolled, followed as it scrolls, so it is the place left however a window then came up
  // over it (a row, the browser's Forward, a notification). Once that window goes, the same tab is scrolled back there.
  // While the page can't load its state no tab shows, so the place is kept.
  const leftAt = useRef<{ tab: PhoneTab; y: number } | null>(null);
  const showsTab = narrow && load.kind === "ok" && fullOn === null;
  useLayoutEffect(() => {
    if (!showsTab) return;
    const left = leftAt.current;
    if (left?.tab === tab && left.y > 0) window.scrollTo(0, left.y);
    const follow = () => {
      leftAt.current = { tab, y: window.scrollY };
    };
    follow();
    window.addEventListener("scroll", follow, { passive: true });
    return () => window.removeEventListener("scroll", follow);
  }, [showsTab, tab]);
  // openFull puts a window full window; on a phone, with the tab Back returns to behind it.
  const openFull = (key: string, from: "windows" | "overview" = "windows") => {
    if (!narrow) {
      goFull(key);
      return;
    }
    setTab(from);
    goFull(key, from);
  };
  // A repo Overview was clicked for: Repos opens its card, and scrolls it into view. On a phone the page scrolls, so the
  // card stops just under the header, which stays at the top, over it; on the desktop the side panel scrolls.
  const [revealing, setRevealing] = useState<string | null>(null);
  const reveal = (card: HTMLElement) => {
    setRevealing(null);
    card.style.scrollMarginTop = narrow ? `${(document.querySelector<HTMLElement>("header.top")?.offsetHeight ?? 0) + 8}px` : "";
    card.scrollIntoView?.({ block: "start" });
  };
  // On a phone Needs you folds into the Windows list: a job or terminal waiting on you whose window isn't on the desktop (its
  // terminal ended while the job runs on) has its row there too, with what Needs you shows. A job that isn't live has
  // its row in Finished instead, which says why it waits on you, so it isn't listed twice.
  const waitingAway: Waiting[] =
    load.kind === "ok"
      ? (needsYou ?? [])
          .filter((n) => !onDesk?.has(waitKey(n)))
          .filter((n) => load.state.jobs.find((x) => x.id === n.job)?.live !== false)
          .map((n): Waiting => {
            const j = load.state.jobs.find((x) => x.id === n.job);
            const t = terminals.find((x) => x.id === n.terminal);
            return {
              key: waitKey(n),
              name: n.name,
              repo: n.repo,
              status: statusWord(j?.status ?? "needs-you"),
              statusKey: j?.status ?? "needs-you",
              worker: (j ?? t)?.worker,
              why: n.why,
              note: n.note,
              details: j ? <JobDetails job={j} /> : t && <TerminalDetails terminal={t} />,
              canShow: !!(j || t),
            };
          })
          // A running job whose window closed (its terminal ended) and that doesn't wait on you keeps a row too: with no
          // Terminals view on a phone, it is the only way back to its window.
          .concat(
            load.state.jobs
              .filter(
                (j) =>
                  j.live &&
                  ended.has(j.id) &&
                  !needsYou?.some((n) => n.job === j.id),
              )
              .map(
                (j): Waiting => ({
                  key: j.id,
                  name: j.name,
                  repo: j.repo,
                  status: statusWord(j.status),
                  statusKey: j.status,
                  worker: j.worker,
                  why: "",
                  details: <JobDetails job={j} />,
                  canShow: true,
                  attention: false,
                }),
              ),
          )
      : [];
  // How many jobs and terminals wait on you, every one Needs you lists: the Overview tab's badge.
  const waitingWindows = needsYou?.length ?? 0;
  // That address goes back to the desktop, in its place in the history, so the window doesn't jump to full window if
  // it comes back (Show window on a job whose terminal ended, a closed tmux window opened again), and Back doesn't land
  // on it again.
  const staleFull = full !== null && onDesk !== null && !onDesk.has(full);
  useEffect(() => {
    if (staleFull) goDesktop(true);
  }, [staleFull]);
  // A request for the keyboard for a window that isn't on the desktop (a job not live) is dropped, so the window
  // doesn't take the keyboard whenever it turns up.
  const focusGone =
    focusReq !== null && onDesk !== null && !onDesk.has(focusReq.key);
  useEffect(() => {
    if (focusGone) setFocusReq(null);
  }, [focusGone]);
  // show is Show window, in Needs you, in the Terminals view and on the desktop's Overview: the job's window, in front, with the keyboard. A
  // window closed because its terminal ended while the job is still running comes back, connecting anew. On a phone
  // it opens full screen, the tab it was opened from or the Windows list behind it, and the keyboard waits for a tap on the terminal (the on-screen
  // keyboard would cover half of it).
  const show = (j: Job) => showKey(j.id);
  const showKey = (key: string, from: "windows" | "overview" = "windows") => {
    setEnded((e) => {
      if (!e.has(key)) return e;
      const next = new Set(e);
      next.delete(key);
      return next;
    });
    if (narrow) {
      if (fullOn !== key) openFull(key, from);
    } else if (fullOn && fullOn !== key) goFull(key);
    raise(key, !narrow);
  };

  // Each returns its act's promise, which settles once the state is read again, so the button stays pending till then.
  const skip = (repo: string, it: QueueItem) => act(() => skipItem(repo, it));
  const unskip = (repo: string, it: QueueItem) => act(() => unskipItem(repo, it));
  // start is Start by hand, on the machine picked (worker "" is this machine; left out, this machine); anyway, of a
  // spec with no tickets yet. In Spotlight its window is then the big one, as any opened by hand; the keyboard stays where
  // it was.
  const start = (repo: string, it: QueueItem, worker?: string, anyway?: boolean) =>
    act(() => startJob(repo, it, { worker, anyway }), (j) => {
      if (layoutRef.current.spotlight && !narrow) raise(j.id, false);
    });
  // resumed shows the window of a job just resumed from the side panel as a start's is shown: in front, the keyboard
  // staying where it was. It may have been minimized as it ended.
  const resumed = (j: Job) => raise(j.id, false);
  const auto = (repo: string, on: boolean) => act(() => setAuto(repo, on));
  const pause = (on: boolean) => act(() => setPaused(on));
  const label = (repo: string, name: string) =>
    act(() => createLabel(repo, name));
  // showNew shows a terminal just opened: its window, in front with the keyboard.
  const showNew = (t: BlankTerminal) => showKey(blankKey(t));
  // openBlank opens a blank terminal, on the machine picked (worker "" this machine; left out, this machine).
  const openBlank = (repo: string, kind: BlankTerminal["kind"], worker?: string) =>
    act(() => openTerminal(repo, kind, worker), showNew);
  // triage is Start triage: the issue's triage terminal (the one open already, if any), shown like a blank terminal.
  const triage = (repo: string, issue: number, worker?: string) =>
    act(() => startTriage(repo, issue, worker), showNew);
  // explain is Explain: the issue's explain terminal, in the same way.
  const explain = (repo: string, issue: number, list: "human" | "waiting", worker?: string) =>
    act(() => startExplain(repo, issue, list, worker), showNew);
  // review is Review, or with fix Review & fix: the pull request's review terminal, in the same way.
  const review = (repo: string, pullRequest: number, fix: boolean, worker?: string) =>
    act(() => startReview(repo, pullRequest, fix, worker), showNew);
  // The forms' calls: a refusal is thrown to the form that sent it, which shows it.
  const add = (req: RepoAdd) => submit(() => addRepo(req));
  const save = (repo: string, edit: RepoEdit) => submit(() => editRepo(repo, edit));
  const remove = (repo: string) => submit(() => removeRepo(repo));
  const saveDefaultModel = (model: Model) => submit(() => setDefaultModel(model));
  const reload = () => submit(reloadConfig);
  const accountEditing: AccountEditing = {
    onAdd: (name, dir) => submit(() => addAccount(name, dir)),
    onEdit: (name, edit) => submit(() => editAccount(name, edit)),
    onRemove: (name) => submit(() => removeAccount(name)),
  };
  // startFresh: the setup screen's Start fresh was confirmed, so the wizard shows and its Finish replaces the file.
  const [startFresh, setStartFresh] = useState(false);
  const finish = (setup: Setup) =>
    submit(async () => {
      const done = await finishSetup(
        startFresh ? { ...setup, startFresh: true } : setup,
      );
      setStartFresh(false);
      // Open at login failing doesn't stop setup: it says why, and the menu bar's Open at login can try again.
      if (done.openAtLoginError)
        setProblem(`Open at login didn't turn on: ${done.openAtLoginError}`);
    });

  // The page's screen follows the config status: the usual console only once a config is loaded.
  const configured =
    load.kind === "ok" && load.state.config.status === "loaded";
  // The getting-started guide shows in place of the console: by itself until it has been seen (so right after
  // Finish setup), and whenever the address asks for it (the header's ? icon).
  const guide =
    load.kind === "ok" &&
    configured &&
    (guideRoute || load.state.guideSeen === false);
  const leaveGuide = () =>
    void act(async () => {
      if (load.kind === "ok" && !load.state.guideSeen) await markGuideSeen();
      goDesktop();
    });

  // A remote device names no folder on the Mac (ADR 0009): until the state says this page is the Mac's, it doesn't.
  const namesFolders = load.kind === "ok" && !load.state.remote.remote;
  // The live terminal, and Sign in (ADR 0009), work on this device: until the state says so, they don't.
  const terminalAllowed = load.kind === "ok" && load.state.remote.terminal;

  // Remote access, while it is on: on every screen, so it is always plain that the console is reachable.
  const remoteChip = load.kind === "ok" && load.state.remote.level && (
    <RemoteChip remote={load.state.remote} onPasskeys={() => setPasskeys(true)} />
  );
  // The chip's Passkeys modal, closed for good once there are no passkeys to offer, and by a window covering the header,
  // as it would lie over the window.
  const offersPasskeys =
    load.kind === "ok" && !!load.state.remote.level && load.state.remote.internet && !load.state.remote.remote;
  if (passkeys && (fullOn !== null || !offersPasskeys)) setPasskeys(false);

  return (
    <ConsoleProvider value={actions}>
    <NamesFolders.Provider value={namesFolders}>
    <TerminalAllowed.Provider value={terminalAllowed}>
    <CloningRepos.Provider value={load.kind === "ok" ? cloningIn(load.state.repos) : []}>
    <WorkerKinds.Provider value={load.kind === "ok" ? kindsOf(load.state.workerHealth) : kindsOf(undefined)}>
    <SkipCloseConfirm.Provider value={load.kind === "ok" && load.state.skipCloseTerminalConfirm === true}>
      {/* Behind a phone's window full screen the header stays, still drawn but out of reach (inert), rather than going
          and coming back: iOS sometimes left a header made anew undrawn until the page scrolled (#77). */}
      <HeaderCovered.Provider value={fullOn !== null}>
        <header className="top" inert={phoneFull}>
          {/* Three zones: the machine at the left, what waits on you in the middle, Auto's state and the buttons at the
              right. On a narrow screen the sides are a line each, with Remote at the end of the first and no version,
              which Settings has too: so a phone's header takes two lines. A slow Mac and what Auto can't do go on lines of
              their own under them. */}
          <div className="header-left">
            <div className="title">
              <h1>Code Factory</h1>
              {load.kind === "ok" && load.state.version && !narrow && (
                <span className="version">{load.state.version}</span>
              )}
            </div>
            {/* The machine's figures show on every screen, the setup one included. */}
            {load.kind === "ok" && (
              <MachineFigures
                machine={load.state.machine}
                workers={load.state.workerMachines}
              />
            )}
            {narrow && remoteChip}
          </div>
          {/* What waits on you, wherever the desktop shows; its place is kept while nothing does. */}
          {load.kind === "ok" && configured && !guide && !narrow && (
            <NeedsYouChip
              items={needsYou ?? []}
              jobs={load.state.jobs}
              terminals={terminals}
              front={front}
              flash={flashing.size > 0 ? flashes : 0}
              onOpen={showKey}
            />
          )}
          <div className="header-right">
            {load.kind === "ok" && configured && (
              <GlobalFinish estimate={load.state.estimate} />
            )}
            {!narrow && remoteChip}
            {/* The global Pause, the guide's ? and the Settings gear, side by side at the header's end. */}
            {(load.kind !== "ok" || configured) && (
              <div className="header-icons">
                {load.kind === "ok" && configured && (
                  <GlobalPause paused={load.state.paused} onPause={pause} />
                )}
                {configured && (
                  <a
                    href="#/guide"
                    className="icon-button"
                    aria-label="Guide"
                    title="Guide"
                    aria-current={guide ? "page" : undefined}
                  >
                    <HelpIcon />
                  </a>
                )}
                <button
                  type="button"
                  className="icon-button"
                  aria-label="Settings"
                  title="Settings"
                  onClick={() => goSettings()}
                >
                  <GearIcon />
                </button>
              </div>
            )}
          </div>
          {load.kind === "ok" && configured && load.state.macSlow && (
            <SlowMac
              remote={load.state.remote.remote}
              auto={load.state.repos.some((r) => r.auto && r.autoRunsOn.includes("mac"))}
            />
          )}
          {load.kind === "ok" && configured && (
            <AutoStatus
              autoHeld={load.state.autoHeld}
              memoryPausedOn={load.state.memoryPausedOn ?? []}
              macTesting={load.state.macTesting}
            />
          )}
        </header>
      </HeaderCovered.Provider>
      {load.kind === "ok" && offersPasskeys && (
        <Modal open={passkeys} onClose={() => setPasskeys(false)} title="Passkeys">
          <Passkeys cloudAvailable={load.state.remote.cloudAvailable} onClose={() => setPasskeys(false)} />
        </Modal>
      )}
      {/* Without a token, when the load failed, or with no config loaded, the page's own message or setup shows instead. */}
      <CanChooseFolder.Provider
        value={load.kind === "ok" && load.state.canChooseFolder}
      >
        <Settings
          // In the installed app it waits for the state: a modal dialog would cover the splash screen.
          open={settings && ((loading && !browserPush.standalone()) || configured)}
          tab={settingsTab ?? "accounts"}
          onClose={() => goDesktop()}
          repos={load.kind === "ok" ? load.state.repos : null}
          accounts={load.kind === "ok" ? load.state.accounts : []}
          defaultModel={load.kind === "ok" ? load.state.defaultModel : "opus"}
          onDefaultModel={saveDefaultModel}
          onSave={save}
          onRemove={remove}
          onAdd={add}
          accountEditing={accountEditing}
          onSignedIn={refresh}
          push={load.kind === "ok" && load.state.remote.push === true}
          version={load.kind === "ok" ? load.state.version : undefined}
          level={load.kind === "ok" ? consoleLevel(load.state.remote) : undefined}
          mac={load.kind === "ok" && !load.state.remote.remote}
          cloudAvailable={load.kind === "ok" && load.state.remote.cloudAvailable}
          cloudAccountPage={load.kind === "ok" ? load.state.remote.cloudAccountPage : undefined}
        />
      </CanChooseFolder.Provider>
      <main>
        {load.kind === "ok" && updateShown(load.state.update) && (
          <UpdateBanner
            info={load.state.update}
            onUpdate={() => act(updateNow)}
          />
        )}
        {/* The suggestion to install the console as an app; it is in the page's flow, so it covers no window's controls. */}
        {load.kind === "ok" && !phoneFull && (
          <InstallBanner level={consoleLevel(load.state.remote)} />
        )}
        {loading && <p role="status">Loading…</p>}
        {load.kind === "noToken" && !load.signIn && (
          <p role="alert">
            This browser has no token for Code Factory: open the link
            Code Factory printed when it started.
          </p>
        )}
        {load.kind === "noToken" && load.signIn && (
          <p role="alert">
            Your passkey session ended.{" "}
            <a href={signInHref(load.signIn)}>Sign in with your passkey</a>
          </p>
        )}
        {load.kind === "noAnswer" && <NoAnswer />}
        {load.kind === "error" && <p role="alert">{load.message}</p>}
        {problem && <p role="alert">{problem}</p>}
        {load.kind === "ok" &&
          (load.state.config.status === "missing" ||
            (load.state.config.status === "invalid" && startFresh)) && (
            <CanChooseFolder.Provider
              value={load.state.canChooseFolder}
            >
              <SetupWizard
                startFresh={startFresh}
                inApp={load.state.openAtLogin ?? false}
                onFinish={finish}
              />
            </CanChooseFolder.Provider>
          )}
        {load.kind === "ok" &&
          load.state.config.status === "invalid" &&
          !startFresh && (
            <ConfigProblem
              status={load.state.config}
              onReload={reload}
              onStartFresh={() => setStartFresh(true)}
            />
          )}
        {guide && <Guide mac={load.kind === "ok" && !load.state.remote.remote} onDone={leaveGuide} />}
        {load.kind === "ok" && configured && !guide && (
          <>
            {narrow && !phoneFull && tab === "overview" && (
              <Overview
                state={load.state}
                onOpen={(key) => showKey(key, "overview")}
                onRepos={() => setTab("repos")}
                onRepo={(repo) => {
                  setRevealing(repo);
                  setTab("repos");
                }}
              />
            )}
            <div className="workspace">
              <CanChooseFolder.Provider
                value={load.state.canChooseFolder}
              >
                <SidePanel
                  state={side}
                  onState={setSide}
                  overview={
                    <Overview
                      state={load.state}
                      onOpen={showKey}
                      onResumed={resumed}
                      onRepos={() => setSide("repos")}
                      onRepo={(repo) => {
                        setRevealing(repo);
                        setSide("repos");
                      }}
                    />
                  }
                  hidden={narrow && (tab !== "repos" || phoneFull)}
                  phone={narrow}
                  running={
                    load.state.jobs.filter((j) => j.live).length +
                    terminals.length
                  }
                  needsYou={{
                    jobs: load.state.jobs.some((j) => j.waitsOnYou),
                    terminals: terminals.some((t) => t.waitKind),
                  }}
                  repos={
                    <>
                      <div className="side-head">
                        <span className="side-title">Repos</span>
                        <RefreshButton readAt={load.state.queuesReadAt} />
                      </div>
                      {load.state.repos.length === 0 ? (
                        <p>No repos in the config yet.</p>
                      ) : (
                        load.state.repos.map((r) => (
                          <RepoPanel
                            key={r.name}
                            repo={r}
                            paused={load.state.paused}
                            defaultOpen={
                              r.name ===
                              lastWorked(load.state.repos, load.state.jobs)
                            }
                            onReveal={revealing === r.name ? reveal : undefined}
                            jobs={load.state.jobs.filter(
                              (j) => j.repo === r.name,
                            )}
                            accounts={load.state.accounts}
                            defaultModel={load.state.defaultModel}
                            onStart={start}
                            onSkip={skip}
                            onUnskip={unskip}
                            onAuto={auto}
                            onSave={save}
                            onCreateLabel={label}
                            onOpenTerminal={openBlank}
                            onTriage={triage}
                            onExplain={explain}
                            onReview={review}
                            onShowTerminal={(id) => showKey(`term:${id}`)}
                            onShowJob={showKey}
                            onRemove={remove}
                          />
                        ))
                      )}
                      <AddRepo
                        accounts={load.state.accounts}
                        onAdd={add}
                      />
                    </>
                  }
                  terminals={
                    <TerminalsView
                      repos={load.state.repos.map((r) => r.name)}
                      jobs={load.state.jobs}
                      terminals={terminals}
                      windows={unowned ?? []}
                      onShowJob={show}
                      onResumed={resumed}
                      onShowTerminal={(t) => showKey(blankKey(t))}
                    />
                  }
                />
              </CanChooseFolder.Provider>
              <Desktop
                items={load.state.jobs
                  .filter((j) => j.live && !ended.has(j.id))
                  .map((j): DeskItem => ({
                    ...jobWindow(j, {
                      ...focusOf(j.id),
                      onEnded: () => setEnded((e) => new Set(e).add(j.id)),
                    }),
                    ...whyOf(j.id),
                    attention: needsYou?.some((n) => n.job === j.id),
                    flash: flashing.has(j.id),
                  }))
                  .concat(
                    terminals
                      .filter((t) => !ended.has(blankKey(t)))
                      .map((t): DeskItem => ({
                        ...blankWindow(t, {
                          ...focusOf(blankKey(t)),
                          onEnded: () =>
                            setEnded((e) => new Set(e).add(blankKey(t))),
                        }),
                        ...whyOf(blankKey(t)),
                        attention: !!t.waitKind,
                        flash: flashing.has(blankKey(t)),
                      })),
                  )
                  .concat(
                    (unowned ?? [])
                      .filter((w) => layout.opened.includes(unownedKey(w)))
                      .map((w) =>
                        unownedWindow(w, {
                          ...focusOf(unownedKey(w)),
                          onEnded: () => closeWindow(unownedKey(w)),
                        }),
                      ),
                  )}
                closed={(unowned ?? [])
                  .filter((w) => !layout.opened.includes(unownedKey(w)))
                  .map((w) => ({ key: unownedKey(w), label: w.name, worker: w.worker }))}
                onOpen={openWindow}
                onClose={closeWindow}
                layout={layout}
                setLayout={setLayout}
                full={fullOn}
                front={front}
                byHand={(key) => shownByHand.current.has(key)}
                onRaise={raise}
                onFull={(key) => openFull(key)}
                onExitFull={() => goDesktop()}
                list={tab === "windows"}
                onRepos={() => setTab("repos")}
                onBack={leaveFull}
                backName={tab === "overview" ? "Back to Overview" : "Back to the windows"}
                waiting={waitingAway}
                finished={
                  narrow &&
                  load.state.jobs.some((j) => !j.live) && (
                    <FinishedJobs
                      jobs={load.state.jobs.filter((j) => !j.live)}
                      waiting={needsYou ?? []}
                    />
                  )
                }
                onShowWaiting={showKey}
              />
            </div>
            {narrow && !phoneFull && (
              <PhoneTabs
                tab={tab}
                onTab={(t) => {
                  window.scrollTo(0, 0); // the tabs share the page's scroll: each opens at its top
                  setTab(t);
                }}
                waiting={waitingWindows}
              />
            )}
          </>
        )}
      </main>
    </SkipCloseConfirm.Provider>
    </WorkerKinds.Provider>
    </CloningRepos.Provider>
    </TerminalAllowed.Provider>
    </NamesFolders.Provider>
    </ConsoleProvider>
  );
}

// lastWorked is the repo a repo panel opens on by default: that of the job started last, whatever its status, among
// the repos still in the config, or the first repo (alphabetically, as the state lists them) when none of them has jobs.
function lastWorked(repos: RepoState[], jobs: Job[]): string | undefined {
  let latest: Job | undefined;
  for (const j of jobs) {
    if (!repos.some((r) => r.name === j.repo)) continue;
    if (!latest || Date.parse(j.started) > Date.parse(latest.started))
      latest = j;
  }
  return latest?.repo ?? repos[0]?.name;
}

// signInHref is the passkey sign-in, carrying the route the page was opened at (a push notification's job): /login
// lands there once signed in.
function signInHref(signIn: string): string {
  const route = window.location.hash;
  return route.startsWith("#/") ? signIn + route : signIn;
}
