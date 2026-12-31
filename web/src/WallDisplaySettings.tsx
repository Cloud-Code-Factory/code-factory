import { useCallback, useEffect, useRef, useState } from "react";
import {
  type DisplayTheme,
  getDisplay,
  getWorkers,
  proposeDisplayToken,
  revokeDisplayToken,
  saveDisplayTheme,
  sendDisplayLink,
  type Worker,
} from "./api";
import { DOCS } from "./docs";
import { Actions, Field } from "./Field";
import { installing } from "./InstallTools";
import { NightHours } from "./NightHours";
import { errorMessage, PendingButton, usePending } from "./Pending";
import { endText, hasLAN, isChange, RemotePending, useRemoteAccess } from "./RemotePending";
import { SettingsTabLink } from "./SettingsTabLink";
import { token } from "./token";
import { WorkerDisplay } from "./WorkerDisplay";
import { and } from "./WorkerProblems";

const UNCHECKED_POLL_MS = 1000; // how often the workers are read again while one has no check yet, as after a restart

// WallDisplaySettings is the Settings modal's Wall display tab, on the Mac's console only: what every wall display shares
// (the display link, night hours, light or dark), then the workers with one on their screen, and setting one up on another
// (WorkerDisplay). shown: its tab is the open one. remove is the worker whose Remove, in Workers, asked for its display to
// go first: the commands for that open here, once, and onRemoveShown clears it.
export function WallDisplaySettings({ shown, remove, onRemoveShown }: { shown: boolean; remove: string | null; onRemoveShown: () => void }) {
  const [workers, setWorkers] = useState<Worker[] | null>(null);
  const [problem, setProblem] = useState("");
  const [workersProblem, setWorkersProblem] = useState("");
  const [note, setNote] = useState("");
  const [saving, save] = usePending();
  const readWorkers = useCallback(async () => {
    try {
      const v = await getWorkers();
      setWorkers(v.workers);
      setWorkersProblem("");
      return v.workers;
    } catch (err: unknown) {
      setWorkersProblem(errorMessage(err));
      return null;
    }
  }, []);
  const { view, read } = useRemoteAccess((change, confirmed) => {
    if (!change.display) return;
    setNote(endText(change, confirmed));
    void readWorkers(); // a new link makes theirs an old one
  });
  const reload = useCallback(async () => {
    await Promise.all([read(), readWorkers()]);
  }, [read, readWorkers]);

  // Read again each time its tab is shown: Remote access and Workers change some of it.
  const asked = useRef({ remove, onRemoveShown });
  asked.current = { remove, onRemoveShown };
  useEffect(() => {
    if (!shown) return;
    read().then(() => setProblem(""), (err: unknown) => setProblem(errorMessage(err)));
    void readWorkers().then((now) => {
      const { remove, onRemoveShown } = asked.current;
      if (remove && now && !now.some((w) => w.alias === remove && w.wallDisplay)) onRemoveShown(); // it is gone already
    });
  }, [shown, read, readWorkers]);
  const unchecked = shown && (workers?.some((w) => !w.cloud && !w.wallDisplay && !w.readiness) ?? false);
  useEffect(() => {
    if (!unchecked) return;
    const t = setInterval(() => void readWorkers(), UNCHECKED_POLL_MS);
    return () => clearInterval(t);
  }, [unchecked, readWorkers]);

  const change = (what: "propose" | "revoke") =>
    void save(async () => {
      setProblem("");
      setNote("");
      try {
        if (what === "propose") {
          await proposeDisplayToken();
          await read();
        } else {
          await revokeDisplayToken();
          await reload();
          setNote("Revoked: wall displays no longer work with the display link."); // a waiting replacement went with it
        }
      } catch (err: unknown) {
        setProblem(errorMessage(err));
      }
    });

  const lan = view !== null && hasLAN(view.settings.level);
  const made = view?.displayTokenMade;
  const pending = view?.pending && isChange(view.pending) ? view.pending : null;
  const linkWaits = pending?.display !== undefined;
  const theme = view?.displayTheme ?? "device";
  return (
    <section aria-labelledby="settings-display" className="display-settings">
      <h3 id="settings-display">Wall display</h3>
      <p className="remote-intro">
        A screen on this network that shows what needs you, what is running and what is up next, and can&apos;t change anything.{" "}
        <a href={`${DOCS}wall-display/`} target="_blank" rel="noopener noreferrer">
          Learn more about the wall display
        </a>
      </p>
      <section aria-labelledby="settings-display-all">
        <h4 id="settings-display-all">For every wall display</h4>
        {!view && !problem && <p>Loading…</p>}
        {view && !lan && (
          <p>
            It needs On this network: turn that on and save it in <SettingsTabLink tab="remote">Remote access</SettingsTabLink> first.
          </p>
        )}
        {lan && made && (
          <p>
            <a href={`/display-link?token=${token() ?? ""}`} target="_blank" rel="noopener noreferrer">
              Show the display link and its QR code
            </a>
          </p>
        )}
        {(lan || made) && (
          <Actions>
            {lan && (
              <button type="button" disabled={saving} onClick={() => change("propose")}>
                {made ? "Replace the display link" : "Create a display link"}
              </button>
            )}
            {made && (
              <button type="button" disabled={saving} onClick={() => change("revoke")}>
                Revoke the display link
              </button>
            )}
          </Actions>
        )}
        {problem && <p role="alert">{problem}</p>}
        {pending && <RemotePending pending={pending} />}
        {pending && !linkWaits && lan && (
          <p>
            Only one change waits at a time: {made ? "Replace" : "Create"} the display link and this one, from Remote access, is dropped.
          </p>
        )}
        {!linkWaits && note && <p role="status">{note}</p>}
        {/* What was sent is said of this link only, not of one made since. */}
        <OldDisplays key={made ?? ""} old={view?.oldDisplays ?? []} reload={reload} />
        {view && (lan || view.nightHours) && <NightHours hours={view.nightHours} reload={async () => void (await read())} />}
        {view && (lan || theme !== "device") && <Theme value={theme} reload={read} />}
      </section>
      <OnWorkers workers={workers} problem={workersProblem} reload={reload} shown={shown} remove={remove} onRemoveShown={onRemoveShown} />
    </section>
  );
}

const THEMES: Record<DisplayTheme, string> = { device: "Match each screen's device", light: "Light", dark: "Dark" };

// Theme is whether every wall display is light or dark. It saves as it is picked; a refusal shows in place.
function Theme({ value, reload }: { value: DisplayTheme; reload: () => Promise<unknown> }) {
  const [saving, run] = usePending();
  const [problem, setProblem] = useState("");
  const [picked, setPicked] = useState<DisplayTheme | null>(null); // the one being saved
  const pick = (theme: DisplayTheme) =>
    void run(async () => {
      setProblem("");
      setPicked(theme);
      try {
        await saveDisplayTheme(theme);
        await reload();
      } catch (err: unknown) {
        setProblem(errorMessage(err));
      } finally {
        setPicked(null);
      }
    });
  return (
    <>
      <div className="fields">
        <Field
          label="Light or dark"
          hint="Every screen follows within seconds, and still dims in night hours. On a worker, the device is its desktop's light or dark setting."
        >
          {(id) => (
            <select id={id} value={picked ?? value} disabled={saving} onChange={(e) => pick(e.target.value as DisplayTheme)}>
              {Object.entries(THEMES).map(([theme, name]) => (
                <option key={theme} value={theme}>
                  {name}
                </option>
              ))}
            </select>
          )}
        </Field>
      </div>
      {problem && <p role="alert">{problem}</p>}
    </>
  );
}

// canHave is whether a wall display can be set up on w's screen: a Linux worker of the operator's own, once it is set up.
const canHave = (w: Worker) => !w.cloud && !w.settingUp && !w.wallDisplay && w.readiness?.os === "linux";

// OnWorkers is the wall displays on workers' own screens: each worker with one, then a picker of those one can be set up on.
function OnWorkers({
  workers,
  problem,
  reload,
  shown,
  remove,
  onRemoveShown,
}: {
  workers: Worker[] | null;
  problem: string;
  reload: () => Promise<void>;
  shown: boolean;
  remove: string | null;
  onRemoveShown: () => void;
}) {
  const [picked, setPicked] = useState("");
  const [found, setFound] = useState<string[]>([]); // the workers without a display where a first setup runs, or failed
  const bare = workers?.filter((w) => !w.cloud && !w.wallDisplay) ?? [];
  // Once it has its display, or is gone, it isn't the one to set up any more.
  if (picked && workers && !bare.some((w) => w.alias === picked)) setPicked("");

  // A first setup that began before Settings was opened, on a worker that has no display to be listed by yet.
  const names = JSON.stringify(bare.map((w) => w.alias));
  useEffect(() => {
    if (!shown) return;
    let current = true;
    const look = async (alias: string) => {
      const { install } = await getDisplay(alias);
      return installing(install) || install.phase === "failed" ? [alias] : [];
    };
    void Promise.all((JSON.parse(names) as string[]).map((alias) => look(alias).catch(() => []))).then((runs) => current && setFound(runs.flat()));
    return () => void (current = false);
  }, [names, shown]);

  if (!workers) return problem ? <p role="alert">{problem}</p> : <p>Loading…</p>;
  const having = workers.filter((w) => w.wallDisplay);
  const choices = bare.filter((w) => canHave(w) || w.alias === picked);
  const checking = bare.some((w) => !w.settingUp && !w.readiness); // whether one can be set up there isn't known yet
  const settingUp = bare.filter((w) => w.alias === picked || found.includes(w.alias));
  // A setup that starts here stays listed, whichever worker is picked next.
  const started = (alias: string) => setFound((f) => (f.includes(alias) ? f : [...f, alias]));
  const display = (w: Worker) => (
    <WorkerDisplay key={w.alias} worker={w} reload={reload} askRemove={shown && remove === w.alias} onAsked={onRemoveShown} onStarted={started} />
  );
  return (
    <>
      {problem && <p role="alert">{problem}</p>}
      <section aria-labelledby="settings-display-workers">
        <h4 id="settings-display-workers">Workers with a wall display</h4>
        {having.length === 0 && <p>None yet.</p>}
        {having.map(display)}
      </section>
      <section aria-labelledby="settings-display-setup">
        <h4 id="settings-display-setup">Set up on a worker</h4>
        {choices.length > 0 ? (
          <div className="fields">
            <Field label="Worker" hint="One with a screen, such as a Raspberry Pi, can show the wall display on it.">
              {(id) => (
                <select id={id} value={picked} onChange={(e) => setPicked(e.target.value)}>
                  <option value="">Choose a worker</option>
                  {choices.map((w) => (
                    <option key={w.alias} value={w.alias}>
                      {w.alias}
                    </option>
                  ))}
                </select>
              )}
            </Field>
          </div>
        ) : checking ? (
          <p role="status">Checking the workers…</p>
        ) : (
          <p>
            There is no {having.length > 0 ? "other " : ""}worker to set one up on. It needs a Linux worker of your own with a screen, such as a Raspberry Pi, with its setup
            checklist finished: see <SettingsTabLink tab="workers">Workers</SettingsTabLink>.
          </p>
        )}
        {settingUp.map(display)}
      </section>
    </>
  );
}

// OldDisplays offers to send the new display link to the workers whose wall display has an old one, and names those it
// couldn't be sent to, and why.
function OldDisplays({ old, reload }: { old: string[]; reload: () => Promise<void> }) {
  const [sent, setSent] = useState<Awaited<ReturnType<typeof sendDisplayLink>> | null>(null);
  const send = async () => {
    setSent(null);
    setSent(await sendDisplayLink());
    await reload();
  };
  return (
    <>
      {old.length > 0 && (
        <div role="group" aria-label="Send the new display link">
          <p>
            {old.length === 1 ? "The wall display" : "The wall displays"} on {and(old)} still {old.length === 1 ? "has" : "have"} the old display link.
          </p>
          <PendingButton busyLabel="Sending…" onClick={send}>
            {`Send the new link to ${and(old)}`}
          </PendingButton>
        </div>
      )}
      {sent && sent.sent.length > 0 && <p role="status">Sent to {and(sent.sent)}.</p>}
      {sent && sent.failed.length > 0 && (
        <ul role="alert" className="plain">
          {sent.failed.map((f) => (
            <li key={f.worker}>
              Not sent to {f.worker}: {f.error}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

