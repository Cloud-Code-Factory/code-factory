import { type KeyboardEvent, type ReactNode, type TouchEvent, useCallback, useEffect, useRef, useState } from "react";
import { type AccountEditing, AccountsPanel } from "./Accounts";
import type { Account, Model, RepoAdd, RepoEdit, RepoState } from "./api";
import { SETTINGS_TABS, type SettingsTab, selectSettingsTab, settingsTabId } from "./hash";
import { Modal } from "./Modal";
import { errorMessage, usePending } from "./Pending";
import { AddRepo, MODEL_NAMES, RepoSettings } from "./Repos";
import { Field } from "./Field";
import { InstallSection } from "./Install";
import { PushNotifications } from "./PushNotifications";
import { SignOut } from "./SignOut";
import { RemoteAccessSettings } from "./RemoteSettings";
import { CloudSettings, RemoteCloudSettings, useCloud } from "./CloudSettings";
import type { ConsoleLevel } from "./webInstall";
import { WallDisplaySettings } from "./WallDisplaySettings";
import { WorkersSettings } from "./Workers";

const tabLabels: Record<SettingsTab, string> = {
  accounts: "Accounts",
  repos: "Repos",
  workers: "Workers",
  remote: "Remote access",
  "wall-display": "Wall display",
  cloud: "Cloud",
};

// Settings is the app-wide Settings modal, open while the address is #/settings… (the menu bar's Settings… opens it
// there): a tab per section, the tab in the route (#/settings/<tab>, hash.ts), only the open tab's panel shown. A
// panel is made when its tab is first opened and then stays, hidden while another tab is open, until Settings closes:
// an edit not yet saved on one (an account, Add worker, Remote access) is still there after a look at another tab.
// Accounts, added, edited and removed here; Repos, each with a button to its own Settings modal (where it can also be
// removed), under the default model they follow, and Add repo, the side panel's own; Workers (Workers.tsx); Remote access
// (RemoteSettings.tsx), with Install the console (Install.tsx) above it; Wall display (WallDisplaySettings.tsx), on the
// Mac's console only; and Cloud (CloudSettings.tsx), once
// Code Factory Cloud has an address: on the Mac's console, and on a remote device while the Mac is signed in. Closing it clears the route.
export function Settings({
  open,
  tab: asked,
  onClose,
  repos,
  accounts,
  defaultModel,
  onDefaultModel,
  onSave,
  onRemove,
  onAdd,
  accountEditing,
  onSignedIn,
  push,
  version,
  level,
  mac,
  cloudAvailable = false,
  cloudAccountPage = "",
}: {
  open: boolean;
  tab: SettingsTab;
  onClose: () => void;
  repos: RepoState[] | null;
  accounts: Account[];
  defaultModel: Model;
  onDefaultModel: (model: Model) => Promise<void>;
  onSave: (repo: string, edit: RepoEdit) => Promise<void>;
  onRemove: (repo: string) => Promise<void>;
  onAdd: (add: RepoAdd) => Promise<void>;
  accountEditing: AccountEditing;
  onSignedIn?: () => Promise<void> | void;
  push?: boolean; // this device came through the Internet level: Remote access offers its push notifications
  version?: string; // Code Factory's, as the server says: shown under every tab, as a narrow screen's header leaves it out
  level?: ConsoleLevel; // where the page came from: Remote access offers to install the console, but not at the LAN level
  mac?: boolean; // this page is the Mac's own console: its Cloud tab signs in and out
  cloudAvailable?: boolean; // Code Factory Cloud has an address, as the server says: without one, nothing mentions it
  cloudAccountPage?: string; // on a remote device while the Mac is signed in to Code Factory Cloud: what its Cloud tab links to
}) {
  const hasCloud = cloudAvailable && (mac === true || cloudAccountPage !== "");
  const tabs = SETTINGS_TABS.filter((t) => (t !== "cloud" || hasCloud) && (t !== "wall-display" || mac === true));
  const tab = tabs.includes(asked) ? asked : tabs[0]!;
  // The Mac's Code Factory Cloud status: the Cloud tab changes it, Remote access offers Relay by it, so a sign-in or
  // sign-out shows in both at once.
  const cloud = useCloud(open && mac === true && cloudAvailable, tab === "remote" || tab === "cloud");
  // The worker whose wall display Workers asked to have removed first, until Wall display shows how.
  const [removeDisplay, setRemoveDisplay] = useState<string | null>(null);
  const displayAsked = useCallback(() => setRemoveDisplay(null), []);
  return (
    <Modal open={open} onClose={onClose} title="Settings">
      <SettingsTabs tabs={tabs} tab={tab} />
      <SettingsPanels tabs={tabs} tab={tab}>
        {{
          accounts: () =>
            accounts.length === 0 && repos === null ? <p>Loading…</p> : <AccountsPanel accounts={accounts} edit={accountEditing} onSignedIn={onSignedIn} />,
          repos: () => (
            <ReposSection
              shown={tab === "repos"}
              repos={repos}
              accounts={accounts}
              defaultModel={defaultModel}
              onDefaultModel={onDefaultModel}
              onSave={onSave}
              onRemove={onRemove}
              onAdd={onAdd}
            />
          ),
          workers: () => (
            <WorkersSettings
              shown={tab === "workers"}
              onRemoveDisplay={(alias) => {
                setRemoveDisplay(alias);
                selectSettingsTab("wall-display");
              }}
            />
          ),
          remote: () => (
            <>
              {level && <InstallSection level={level} />}
              {push && <PushNotifications />}
              {push && <SignOut />}
              <RemoteAccessSettings shown={tab === "remote"} mac={mac} cloud={cloud.status} cloudProblem={cloud.problem} cloudAvailable={cloudAvailable} />
            </>
          ),
          "wall-display": () => <WallDisplaySettings shown={tab === "wall-display"} remove={removeDisplay} onRemoveShown={displayAsked} />,
          cloud: () => (mac ? <CloudSettings cloud={cloud} /> : <RemoteCloudSettings accountPage={cloudAccountPage} />),
        }}
      </SettingsPanels>
      <div className="actions modal-actions">
        {version && <span className="settings-version">Code Factory {version}</span>}
        <button type="button" onClick={onClose}>
          Close
        </button>
      </div>
    </Modal>
  );
}

const panelId = (t: SettingsTab) => `settings-panel-${t}`;

// SettingsTabs is the tab bar: one line, scrolling sideways when the window is narrow, with the open tab kept in view.
// Arrow keys, Home and End move between tabs, and only the open tab is in the tab order.
function SettingsTabs({ tabs, tab }: { tabs: SettingsTab[]; tab: SettingsTab }) {
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const open = bar.current?.querySelector<HTMLElement>('[aria-selected="true"]');
    open?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    // Focus on another tab's button follows: #/settings/cloud opens at the first tab until the state says there is a
    // Cloud tab.
    if (bar.current?.contains(document.activeElement)) open?.focus();
  }, [tab]);
  const key = (e: KeyboardEvent) => {
    const at = tabs.indexOf(tab);
    const last = tabs.length - 1;
    const to = { ArrowRight: Math.min(at + 1, last), ArrowLeft: Math.max(at - 1, 0), Home: 0, End: last }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    const next = tabs[to]!;
    selectSettingsTab(next);
    document.getElementById(settingsTabId(next))?.focus();
  };
  return (
    <div role="tablist" aria-label="Settings sections" className="tabs" ref={bar} onKeyDown={key}>
      {tabs.map((t) => (
        <button
          key={t}
          type="button"
          role="tab"
          id={settingsTabId(t)}
          aria-selected={t === tab}
          aria-controls={panelId(t)}
          tabIndex={t === tab ? 0 : -1}
          onClick={() => selectSettingsTab(t)}
          onFocus={(e) => e.currentTarget.scrollIntoView?.({ block: "nearest", inline: "nearest" })}
        >
          {tabLabels[t]}
        </button>
      ))}
    </div>
  );
}

// SettingsPanels is a panel for each tab opened so far (its content, made by children), only tab's shown. It is
// inside the Modal, which renders it only while open, so each opening starts with the open tab's alone.
function SettingsPanels({ tabs, tab, children }: { tabs: SettingsTab[]; tab: SettingsTab; children: Record<SettingsTab, () => ReactNode> }) {
  // Adding the open tab while rendering is safe to repeat: a tab once opened stays.
  const opened = useRef(new Set<SettingsTab>());
  opened.current.add(tab);
  return tabs.filter((t) => opened.current.has(t)).map((t) => (
    <SettingsPanel key={t} tabs={tabs} tab={t} open={tab}>
      {children[t]()}
    </SettingsPanel>
  ));
}

// SettingsPanel is tab's panel, hidden unless tab is the open one; the open one is the part of the modal that scrolls.
// On a touch screen a sideways swipe on it moves to the next or previous tab (swipeTab).
function SettingsPanel({ tabs, tab, open, children }: { tabs: SettingsTab[]; tab: SettingsTab; open: SettingsTab; children: ReactNode }) {
  const start = useRef<{ x: number; y: number } | null>(null);
  const touchStart = (e: TouchEvent<HTMLDivElement>) => {
    const t = e.touches[0];
    start.current = e.touches.length === 1 && t && swipeCanStart(e.target, e.currentTarget) ? { x: t.clientX, y: t.clientY } : null;
  };
  const touchEnd = (e: TouchEvent<HTMLDivElement>) => {
    const from = start.current;
    start.current = null;
    const t = e.changedTouches[0];
    if (!from || !t) return;
    const next = swipeTab(tabs, tab, t.clientX - from.x, t.clientY - from.y);
    if (next) selectSettingsTab(next);
  };
  return (
    <div
      role="tabpanel"
      id={panelId(tab)}
      aria-labelledby={settingsTabId(tab)}
      className="tab-panel"
      hidden={tab !== open}
      tabIndex={-1}
      onTouchStart={touchStart}
      onTouchEnd={touchEnd}
      onTouchCancel={() => (start.current = null)}
    >
      {children}
    </div>
  );
}

// SWIPE_PX is how far sideways a swipe goes before it counts.
export const SWIPE_PX = 50;

// swipeTab is the one of tabs a touch swipe of (dx, dy) on tab's panel moves to, or null: it must be clearly sideways (more
// than SWIPE_PX, and more sideways than up or down). Leftward is the next tab, rightward the previous; there is no
// wrap-around past the first or last.
export function swipeTab(tabs: readonly SettingsTab[], tab: SettingsTab, dx: number, dy: number): SettingsTab | null {
  if (Math.abs(dx) <= SWIPE_PX || Math.abs(dx) <= Math.abs(dy)) return null;
  const to = tabs.indexOf(tab) + (dx < 0 ? 1 : -1);
  return tabs[to] ?? null;
}

// swipeCanStart says whether a touch that began on target, inside panel, may swipe between tabs: not on a control
// that takes typing or a choice, and not on anything between it and the panel that scrolls sideways (a long ssh error,
// a remote link), whose own sideways scroll it is.
export function swipeCanStart(target: EventTarget, panel: HTMLElement): boolean {
  // A modal opened from the panel (a repo's Settings, a sign-in) is portaled out of it, but React still passes its
  // touches up here: only a touch inside the panel itself may swipe.
  if (!(target instanceof Element) || !panel.contains(target)) return false;
  if (target.closest("input, textarea, select, [contenteditable='true']")) return false;
  for (let el: Element | null = target; el && el !== panel; el = el.parentElement) {
    const x = getComputedStyle(el).overflowX;
    if ((x === "auto" || x === "scroll") && el.scrollWidth > el.clientWidth) return false;
  }
  return true;
}

// DefaultModel picks the default model. It saves as it is picked, for sessions started after it; a refusal shows in
// place.
function DefaultModel({ value, onChange }: { value: Model; onChange: (model: Model) => Promise<void> }) {
  const [saving, run] = usePending();
  const [problem, setProblem] = useState<string | null>(null);
  const [picked, setPicked] = useState<Model | null>(null); // the model being saved
  const pick = (model: Model) =>
    void run(async () => {
      setProblem(null);
      setPicked(model);
      try {
        await onChange(model);
      } catch (err) {
        setProblem(errorMessage(err));
      } finally {
        setPicked(null);
      }
    });
  return (
    <div className="fields">
      <Field label="Default model" hint="The model new jobs and Claude terminals start on, in every repo whose own Model is Default. It overrides the model in an account's Claude settings.">
        {(id) => (
          <select id={id} value={picked ?? value} disabled={saving} onChange={(e) => pick(e.target.value as Model)}>
            <option value="opus">{MODEL_NAMES.opus}</option>
            <option value="sonnet">{MODEL_NAMES.sonnet}</option>
          </select>
        )}
      </Field>
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}

// ReposSection is the Repos tab: the default model, then the repos, each with a button to its own Settings modal, and Add repo. It waits on
// the repos list, which the other tabs don't: Loading… until the list comes, hidden or not.
function ReposSection({
  shown,
  repos,
  accounts,
  defaultModel,
  onDefaultModel,
  onSave,
  onRemove,
  onAdd,
}: {
  shown: boolean; // its tab is the open one: a repo's Settings modal goes aside with it
  repos: RepoState[] | null;
  accounts: Account[];
  defaultModel: Model;
  onDefaultModel: (model: Model) => Promise<void>;
  onSave: (repo: string, edit: RepoEdit) => Promise<void>;
  onRemove: (repo: string) => Promise<void>;
  onAdd: (add: RepoAdd) => Promise<void>;
}) {
  return (
    <section aria-labelledby="settings-repos">
      <h3 id="settings-repos">Repos</h3>
      {repos === null ? (
        <p>Loading…</p>
      ) : (
        <>
          <DefaultModel value={defaultModel} onChange={onDefaultModel} />
          {repos.length === 0 ? (
            <p>No repos in the config yet.</p>
          ) : (
            <ul aria-labelledby="settings-repos">
              {repos.map((r) => (
                <li key={r.name}>
                  <span>{r.name}</span>{" "}
                  <RepoSettings
                    repo={r}
                    accounts={accounts}
                    defaultModel={defaultModel}
                    onSave={onSave}
                    onRemove={onRemove}
                    label={`Settings for ${r.name}`}
                    aside={!shown}
                  />
                </li>
              ))}
            </ul>
          )}
          <AddRepo accounts={accounts} onAdd={onAdd} />
        </>
      )}
    </section>
  );
}
