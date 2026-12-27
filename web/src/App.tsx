import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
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
  getState,
  markGuideSeen,
  reloadConfig,
  type Job,
  NoToken,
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
  startTriage,
  type State,
  unskipItem,
  type Window,
} from "./api";
import { GlobalPause } from "./Auto";
import { RepoPanel } from "./RepoPanel";
import { RefreshButton } from "./Refresh";
import { SidePanel } from "./SidePanel";
import { CanChooseFolder, NamesFolders } from "./FolderField";
import { AddRepo } from "./Repos";
import { ConfigProblem, SetupWizard } from "./Setup";
import { NeedsYouPanel, waitKey } from "./NeedsYou";
import { useVariant } from "./prototype/variant"; // PROTOTYPE
import { VariantA, VariantB, VariantC } from "./prototype/variants"; // PROTOTYPE
import { statusWord } from "./statusWords";
import { MergeButton } from "./Merge";
import { NothingToBuildButtons } from "./NothingToBuild";
import { type DeskItem, Desktop } from "./desktop/Desktop";
import type { Waiting } from "./desktop/WindowList";
import { frontWindow, loadLayout, raised, saveLayout, withWindow } from "./desktop/layout";
import { useHeldWhilePressed } from "./pressHold";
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
import { blankKey, blankWindow, FinishedJobs, TerminalDetails, TerminalsView } from "./Terminals";
import { takeToken } from "./token";
import { RemoteChip } from "./Remote";
import { TerminalAllowed } from "./Terminal";
import { useFavicon } from "./favicon";
import { MachineFigures } from "./Resources";
import { UpdateBanner, updateShown } from "./Update";
import { reloadPage } from "./reload";
import { browserPush } from "./webPush";
import { InstallBanner } from "./Install";
import { consoleLevel } from "./webInstall";

type Load =
  | { kind: "loading" }
  | { kind: "ok"; state: State }
  | { kind: "noToken"; signIn?: string }
  | { kind: "error"; message: string };

const TICK_MS = 5000; // how often the page asks for the state again
const RESTART_GRACE_MS = 2 * 60_000; // how long the page waits for code-factory to come back from an upgrade's restart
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
  const variant = useVariant(); // PROTOTYPE
  const [tab, setTab] = useState<PhoneTab>(() => (parseFull(window.location.hash) !== null ? "windows" : "overview"));
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  // The installed app's splash screen (splash.ts) is in the page from before this script ran, over everything but a
  // modal dialog; it goes for good, before the next paint, once there is anything else to show.
  const loading = load.kind === "loading";
  useLayoutEffect(() => {
    if (!loading) document.getElementById("splash")?.remove();
  }, [loading]);
  const [problem, setProblem] = useState<string | null>(null);
  // The desktop's arrangement, kept in this browser; the job the address puts full window; the jobs whose session
  // ended (their window closes, the job stays listed); and the one pending request to give a window's terminal the
  // keyboard, which that terminal takes once and drops (a remount doesn't take the keyboard again).
  const [layout, setLayout] = useState(loadLayout);
  useEffect(() => saveLayout(layout), [layout]);
  const full = useFull();
  const settingsTab = useSettingsTab();
  const settings = settingsTab !== null;
  const guideRoute = useGuide();
  // At the Internet level the service worker is installed as the page loads: it shows push notifications and opens
  // the console at a tap (ADR 0008). Nowhere else: the LAN level has no secure context, and loopback gets no push.
  const pushHere = load.kind === "ok" && load.state.remote.push === true;
  useEffect(() => {
    if (pushHere && browserPush.canPush()) browserPush.register().catch(() => {});
  }, [pushHere]);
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
  const raise = (id: string, withKeyboard: boolean) => {
    setLayout((l) => raised(l, id));
    if (withKeyboard) askFocus(id);
  };
  // The jobs and terminals that started waiting on you since the page last looked flash for a moment (not those already waiting
  // when the page opened).
  const waiting = useRef<ReadonlySet<string> | null>(null);
  const [flashing, setFlashing] = useState<ReadonlySet<string>>(new Set());
  const flashTimers = useRef(new Set<number>());
  useEffect(() => {
    const timers = flashTimers.current;
    return () => timers.forEach((t) => window.clearTimeout(t));
  }, []);
  const needsYou = load.kind === "ok" ? (load.state.needsYou ?? []) : null;
  const needsKey = needsYou?.map(waitKey).join("\n");
  // whyOf is why a window waits on you, and what to know before answering, as Needs you says it: a phone's list row shows it.
  const whyOf = (key: string) => {
    const n = needsYou?.find((x) => waitKey(x) === key);
    return n ? { why: n.why, note: n.note } : {};
  };
  // The tab's icon carries a dot while something needs you; while loading, without a token or on an error, it has none.
  useFavicon((needsYou?.length ?? 0) > 0);
  useEffect(() => {
    if (!needsYou) return;
    const now = new Set(needsYou.map(waitKey));
    const fresh = waiting.current
      ? [...now].filter((id) => !waiting.current!.has(id))
      : [];
    waiting.current = now;
    if (fresh.length === 0) return;
    setFlashing((f) => new Set([...f, ...fresh]));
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
    setLayout((l) => withWindow(l, key, false));
    askFocus(key);
  };
  const closeWindow = (key: string) =>
    setLayout((l) => {
      const { [key]: _gone, ...wins } = l.wins;
      return { ...l, wins, opened: l.opened.filter((k) => k !== key) };
    });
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
  // The Needs you banner is hidden while the window in front is one that needs you: that window says why itself. Both
  // move what's under them as they come and go, so neither changes while the pointer is down.
  const front = frontWindow(layout, onDesk ?? [], fullOn);
  const frontWait = narrow ? undefined : needsYou?.find((n) => waitKey(n) === front);
  const { banner, reason } = useHeldWhilePressed({
    banner: frontWait && variant === "today" ? [] : (needsYou ?? []),
    reason: frontWait && front ? { key: front, why: frontWait.why, note: frontWait.note } : null,
  });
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
  // A repo a phone's Overview was tapped for: the Repos tab opens its card, and scrolls it to just under the header,
  // which stays at the top of the page, over it.
  const [revealing, setRevealing] = useState<string | null>(null);
  const reveal = (card: HTMLElement) => {
    setRevealing(null);
    card.style.scrollMarginTop = `${(document.querySelector<HTMLElement>("header.top")?.offsetHeight ?? 0) + 8}px`;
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
  // show is Show window, in Needs you and in the Terminals view: the job's window, in front, with the keyboard. A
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

  // restarting: the last state said an upgrade is running or code-factory is restarting after one. The restarting
  // state lasts well under one poll, so a running upgrade counts too. While it's away the console stays as it was;
  // once it's back (a fresh server: no upgrade, idle), the page loads again, for the new version's page. A failed
  // upgrade (running, then failed) doesn't reload. Away for longer than RESTART_GRACE_MS, the restart didn't come
  // back, and the page says it can't reach code-factory as usual (still reloading if it does come back).
  const restarting = useRef(false);
  const awaySince = useRef<number | null>(null);
  const refresh = useCallback(async (signal?: AbortSignal) => {
    try {
      const state = await getState(signal);
      const upgrade = state.update.upgrade.state;
      if (restarting.current && upgrade === "idle") {
        reloadPage();
        return;
      }
      restarting.current = upgrade === "running" || upgrade === "restarting";
      awaySince.current = null;
      setLoad({ kind: "ok", state });
    } catch (err: unknown) {
      if (signal?.aborted) return;
      if (restarting.current) {
        const now = Date.now();
        awaySince.current ??= now;
        if (now - awaySince.current < RESTART_GRACE_MS) return;
      }
      setLoad(
        err instanceof NoToken
          ? { kind: "noToken", signIn: err.signIn }
          : { kind: "error", message: String(err) },
      );
    }
  }, []);

  useEffect(() => {
    const ctl = new AbortController();
    void refresh(ctl.signal);
    const tick = window.setInterval(() => void refresh(ctl.signal), TICK_MS);
    return () => {
      ctl.abort();
      window.clearInterval(tick);
    };
  }, [refresh]);

  // act runs one of the page's calls, says why if it was refused, and reads the state again.
  const act =
    (call: (repo: string, it: QueueItem) => Promise<unknown>) =>
    async (repo: string, it: QueueItem) => {
      setProblem(null);
      try {
        await call(repo, it);
      } catch (err: unknown) {
        setProblem(err instanceof Error ? err.message : String(err));
      }
      await refresh();
    };
  // Each returns its call's promise, which settles once the state is read again, so the button stays pending till then.
  const skip = act(skipItem);
  const unskip = act(unskipItem);
  const run = async (call: () => Promise<unknown>) => {
    setProblem(null);
    try {
      await call();
    } catch (err: unknown) {
      setProblem(err instanceof Error ? err.message : String(err));
    }
    await refresh();
  };
  // start is Start by hand, on the machine picked (worker "" is this machine; left out, this machine); anyway, of a
  // spec with no tickets yet.
  const start = (repo: string, it: QueueItem, worker?: string, anyway?: boolean) =>
    run(() => startJob(repo, it, { worker, anyway }));
  const auto = (repo: string, on: boolean) => run(() => setAuto(repo, on));
  const pause = (on: boolean) => run(() => setPaused(on));
  const label = (repo: string, name: string) =>
    run(() => createLabel(repo, name));
  // openBlank opens a blank terminal, on the machine picked (worker "" this machine; left out, this machine), and shows
  // its window, in front with the keyboard.
  const openBlank = (repo: string, kind: BlankTerminal["kind"], worker?: string) =>
    run(async () => {
      const t = await openTerminal(repo, kind, worker);
      await refresh();
      showKey(blankKey(t));
    });
  // triage is Start triage: the issue's triage terminal (the one open already, if any), shown like a blank terminal.
  const triage = (repo: string, issue: number, worker?: string) =>
    run(async () => {
      const t = await startTriage(repo, issue, worker);
      await refresh();
      showKey(blankKey(t));
    });
  // review is Review, or with fix Review & fix: the pull request's review terminal, in the same way.
  const review = (repo: string, pullRequest: number, fix: boolean, worker?: string) =>
    run(async () => {
      const t = await startReview(repo, pullRequest, fix, worker);
      await refresh();
      showKey(blankKey(t));
    });
  // add, save, remove and the account calls throw a refusal to the form that sent it, which shows it.
  const add = async (req: RepoAdd) => {
    await addRepo(req);
    await refresh();
  };
  const changeAccounts = async (call: () => Promise<void>) => {
    await call();
    await refresh();
  };
  // startFresh: the setup screen's Start fresh was confirmed, so the wizard shows and its Finish replaces the file.
  const [startFresh, setStartFresh] = useState(false);
  const finish = async (setup: Setup) => {
    const done = await finishSetup(
      startFresh ? { ...setup, startFresh: true } : setup,
    );
    setStartFresh(false);
    // Open at login failing doesn't stop setup: it says why, and the menu bar's Open at login can try again.
    if (done.openAtLoginError)
      setProblem(`Open at login didn't turn on: ${done.openAtLoginError}`);
    await refresh();
  };
  const reload = async () => {
    await reloadConfig();
    await refresh();
  };
  const save = async (repo: string, edit: RepoEdit) => {
    await editRepo(repo, edit);
    await refresh();
  };
  const saveDefaultModel = async (model: Model) => {
    await setDefaultModel(model);
    await refresh();
  };
  const remove = async (repo: string) => {
    await removeRepo(repo);
    await refresh();
  };
  const accountEditing: AccountEditing = {
    onAdd: (name, dir) => changeAccounts(() => addAccount(name, dir)),
    onEdit: (name, edit) => changeAccounts(() => editAccount(name, edit)),
    onRemove: (name) => changeAccounts(() => removeAccount(name)),
  };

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
    void run(async () => {
      if (load.kind === "ok" && !load.state.guideSeen) await markGuideSeen();
      goDesktop();
    });

  // A remote device names no folder on the Mac (ADR 0009): until the state says this page is the Mac's, it doesn't.
  const namesFolders = load.kind === "ok" && !load.state.remote.remote;
  // The live terminal, and Sign in (ADR 0009), work on this device: until the state says so, they don't.
  const terminalAllowed = load.kind === "ok" && load.state.remote.terminal;

  // PROTOTYPE
  const needs = load.kind === "ok" && configured && !guide && !narrow && variant !== "today" ? {
    items: banner,
    jobs: load.state.jobs,
    terminals,
    front,
    onOpen: (key: string) => showKey(key),
    actions: (j: Job) => (
      <>
        <MergeButton job={j} onProblem={setProblem} onChange={refresh} />
        <NothingToBuildButtons job={j} onProblem={setProblem} onChange={refresh} />
      </>
    ),
  } : null;

  return (
    <NamesFolders.Provider value={namesFolders}>
    <TerminalAllowed.Provider value={terminalAllowed}>
      {/* Behind a phone's window full screen the header stays, still drawn but out of reach (inert), rather than going
          and coming back: iOS sometimes left a header made anew undrawn until the page scrolled (#77). */}
      <HeaderCovered.Provider value={phoneFull}>
        <header className="top" inert={phoneFull}>
          <div className="title">
            <h1>Code Factory</h1>
            {load.kind === "ok" && load.state.version && (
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
          {needs && variant === "B" && <VariantB {...needs} />}
          {load.kind === "ok" && configured && (
            <GlobalPause
              paused={load.state.paused}
              memoryPaused={load.state.memoryPaused}
              memoryPausedOn={load.state.memoryPausedOn ?? []}
              macTesting={load.state.macTesting}
              estimate={load.state.estimate}
              onPause={pause}
            />
          )}
          {/* Remote access, while it is on: on every screen, so it is always plain that the console is reachable. */}
          {load.kind === "ok" && load.state.remote.level && (
            <RemoteChip remote={load.state.remote} />
          )}
          {/* The guide's ? and the Settings gear, side by side at the header's end. */}
          {(load.kind !== "ok" || configured) && (
            <div className="header-icons">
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
        </header>
      </HeaderCovered.Provider>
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
          onSignedIn={() => refresh()}
          push={load.kind === "ok" && load.state.remote.push === true}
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
            onUpdate={() => run(updateNow)}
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
            {!narrow && variant === "today" && (
              <NeedsYouPanel
                items={banner}
                jobs={load.state.jobs}
                terminals={terminals}
                onOpen={showKey}
                actions={(j) => (
                  <>
                    <MergeButton
                      job={j}
                      onProblem={setProblem}
                      onChange={refresh}
                    />
                    <NothingToBuildButtons
                      job={j}
                      onProblem={setProblem}
                      onChange={refresh}
                    />
                  </>
                )}
              />
            )}
            {narrow && !phoneFull && tab === "overview" && (
              <Overview
                state={load.state}
                onOpen={(key) => showKey(key, "overview")}
                onRepos={() => setTab("repos")}
                onRepo={(repo) => {
                  setRevealing(repo);
                  setTab("repos");
                }}
                onProblem={setProblem}
                onChange={refresh}
              />
            )}
            <div className="workspace">
              <CanChooseFolder.Provider
                value={load.state.canChooseFolder}
              >
                <SidePanel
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
                        <RefreshButton
                          readAt={load.state.queuesReadAt}
                          onChange={refresh}
                          onProblem={setProblem}
                        />
                      </div>
                      {load.state.repos.length === 0 ? (
                        <p>No repos in the config yet.</p>
                      ) : (
                        load.state.repos.map((r) => (
                          <RepoPanel
                            key={r.name}
                            repo={r}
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
                            onReview={review}
                            onShowTerminal={(id) => showKey(`term:${id}`)}
                            onShowJob={showKey}
                            onProblem={setProblem}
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
                      onShowTerminal={(t) => showKey(blankKey(t))}
                      onProblem={setProblem}
                      onChange={refresh}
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
                      onProblem: setProblem,
                      onChange: refresh,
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
                          onProblem: setProblem,
                          onChange: refresh,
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
                reason={narrow ? null : reason}
                proto={needs ? { line: variant === "A" && <VariantA {...needs} />, card: variant === "C" && <VariantC {...needs} /> } : undefined}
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
                      onProblem={setProblem}
                      onChange={refresh}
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
    </TerminalAllowed.Provider>
    </NamesFolders.Provider>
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
