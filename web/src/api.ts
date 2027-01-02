import type * as server from "./generated/server";
import { passkeySessionMayExist, token } from "./token";
import { limitSays } from "./githubLimit";

// The server's API, as internal/server answers it. Its types are generated from the Go types (web/src/generated/, make
// gen; ADR 0011) and re-exported here, some under the console's own names; this file adds the calls, and the types
// only the console has.
export type {
  Account,
  BlankTerminal,
  CloudAccount,
  CloudApp,
  CloudWorkers,
  CloudSignIn,
  CloudStatus,
  ConfigStatus,
  DisplayLinksSent,
  Enrollment,
  GitHubRepo,
  GlobalEstimate,
  Guide,
  Job,
  ListedIssue,
  MacSuggestion,
  NeedsYou,
  NightHoursEdit,
  Passkey,
  Passkeys,
  Pause,
  PendingElsewhere,
  OpenPullRequest,
  PushDevice,
  PushStatus,
  PushSubscription as PushSubscriptionInfo,
  QueueItem,
  RelayStatus,
  RemoteAccess,
  RemoteChange,
  RemoteSettings,
  RemoteStatus,
  RepoAdd,
  RepoAdded,
  RepoConfig,
  RepoEstimate,
  RepoState,
  Setup,
  State,
  UsageWindow,
  VersionInfo,
  Window,
  WorkerConnect,
  WorkerMachine,
  WorkerRepo,
  WorkerView as Worker,
  Workers,
} from "./generated/server";
export type { ClaudeFolder, Labels, NightHours } from "./generated/config";
export type { State as LoginState } from "./generated/login";
export type { Machine as MachineUse, Use as TreeUse } from "./generated/resources";
export type { Machine } from "./generated/scheduler";
export type { Held as HeldIssue, Item, MissingLabel } from "./generated/tracker";
export type { Upgrade } from "./generated/update";
export type { AccountCheck as WorkerAccount, CapacityTest, DisplayCheck, DisplayProblem, DisplayState, Install, InstallCommand, InstallPlan, JobSuggestion, Login, Numbers, Problem, Readiness, SetupAccount, SetupStep } from "./generated/workers";

import type {
  Account,
  BlankTerminal,
  CloudStatus,
  ConfigStatus,
  Enrollment,
  GitHubRepo,
  Guide,
  Job,
  ListedIssue,
  MacSuggestion,
  Passkeys,
  PushStatus,
  PushSubscription as PushSubscriptionInfo,
  QueueItem,
  RemoteAccess,
  RemoteChange,
  RemoteSettings,
  RepoAdd,
  RepoAdded,
  Setup,
  State,
  VersionInfo,
  WorkerView as Worker,
  WorkerConnect,
  Workers,
} from "./generated/server";
import type { ClaudeFolder } from "./generated/config";
import type { State as LoginState } from "./generated/login";
import type { Item } from "./generated/tracker";
import type { CapacityTest, DisplayCheck, DisplayState, Install, InstallPlan, Readiness } from "./generated/workers";

// Why an estimate has no finish: no job merged since Auto was turned on (not-yet), Auto is paused, or no work is left;
// with Auto off, no job ever merged to learn a job length from (no-history) or no jobs running (no-jobs).
export type NoFinish = NonNullable<server.RepoEstimate["why"]>;

// RepoEdit is a change to a repo's config (POST /api/repo, the repo named apart): only the fields given change. Merge
// applies to running jobs too (switched to Auto, their pull requests waiting for the Merge click merge); the rest
// applies to jobs started after it. A folder must be a checkout of the same repo; an empty label name is its default.
export type RepoEdit = Omit<server.RepoEdit, "name">;

// AccountEdit is a change to an account (POST /api/account, the account named apart): a new name, a new config
// folder or a new usage cap (1 to 100). An account repos use can't be renamed; the default account's only change is
// its usage cap.
export type AccountEdit = Omit<server.AccountEdit, "name">;

// numbers is a spec's number, or a group's issue numbers. An item's fields depend on its kind (internal/tracker Item,
// whose omitempty leaves out the other kind's): a spec has its number and title, a group its issues, so each is
// optional here. An absent title or issue list is an empty one, as in Go; but no issue is numbered 0, so a spec sent
// without its number has no numbers, and Start and Skip refuse it rather than post a made-up one.
export function numbers(it: Item): number[] {
  if (it.kind === "spec") return it.number ? [it.number] : [];
  return (it.issues ?? []).map((i) => i.number);
}

// issueUrl is an issue's (or spec's) page on GitHub: repos are always on github.com.
export function issueUrl(repo: string, n: number): string {
  return `https://github.com/${repo}/issues/${n}`;
}

// pullUrl is a pull request's page on GitHub.
export function pullUrl(repo: string, n: number): string {
  return `https://github.com/${repo}/pull/${n}`;
}

// itemRequest names a queue item to the server, as /api/start, /api/skip and /api/unskip take it.
// An item with no numbers throws, so nothing is posted for it.
function itemRequest(repo: string, it: QueueItem) {
  const ns = numbers(it);
  if (ns.length === 0) throw new Error("The server sent this item without its issue numbers.");
  return it.kind === "spec" ? { repo, number: ns[0] } : { repo, kind: "issues", numbers: ns };
}

// getPush asks about the browser whose current subscription's endpoint is endpoint (null: it has none, so off).
export async function getPush(endpoint: string | null): Promise<PushStatus> {
  return call(endpoint ? `/api/push?endpoint=${encodeURIComponent(endpoint)}` : "/api/push", {});
}

export async function pushOn(sub: PushSubscriptionInfo): Promise<void> {
  await call("/api/push/subscribe", { method: "POST", body: JSON.stringify(sub) });
}

// pushOff turns off the device whose subscription's endpoint is endpoint; its passkey's other devices keep theirs.
export async function pushOff(endpoint: string): Promise<void> {
  await call("/api/push/unsubscribe", { method: "POST", body: JSON.stringify({ endpoint }) });
}

export async function listPasskeys(): Promise<Passkeys> {
  return call("/api/passkeys", {});
}

export async function addPasskey(): Promise<Enrollment> {
  return call("/api/passkeys/enroll", { method: "POST" });
}

export async function revokePasskey(id: string): Promise<void> {
  await call("/api/passkeys/revoke", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
}

// signOutPasskeyDevices is Sign out its devices on the Mac's console: every session of the passkey ends and its
// devices' push notifications go; the passkey stays approved.
export async function signOutPasskeyDevices(id: string): Promise<void> {
  await call("/api/passkeys/signout", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
}

// signOut is Sign out on a device at the Internet level: its own passkey session ends, and its cookie with it.
export async function signOut(): Promise<void> {
  await call("/api/passkey/signout", { method: "POST" });
}

export async function getRemoteAccess(): Promise<RemoteAccess> {
  return call("/api/remote-access", {});
}

export async function saveRemoteAccess(
  settings: RemoteSettings,
): Promise<{ applied: boolean; pending?: RemoteChange; error?: string }> {
  return call("/api/remote-access", {
    method: "POST",
    body: JSON.stringify(settings),
  });
}

// The wall display's token: making or replacing it waits for the Mac to confirm it, revoking it applies at once. The
// token itself is only on the display link's page, never in an answer.
export async function proposeDisplayToken(): Promise<{ pending: RemoteChange }> {
  return call("/api/display-token", { method: "POST" });
}

export async function revokeDisplayToken(): Promise<void> {
  await call("/api/display-token/revoke", { method: "POST" });
}

// sendDisplayLink writes the new display link on the workers whose wall display has an old one (RemoteAccess.oldDisplays):
// it answers which have it now, and which couldn't get it and why.
export async function sendDisplayLink(): Promise<server.DisplayLinksSent> {
  return call("/api/display-link/send", { method: "POST" });
}

// saveNightHours turns the wall displays' night hours on or off, or changes them, at once.
export async function saveNightHours(edit: server.NightHoursEdit): Promise<void> {
  await call("/api/night-hours", { method: "POST", body: JSON.stringify(edit) });
}

// DisplayTheme is whether the wall displays are light, dark, or each as its device is.
export type DisplayTheme = server.DisplayThemeEdit["theme"];

// saveDisplayTheme sets the theme of every wall display, at once: each follows with its next read.
export async function saveDisplayTheme(theme: DisplayTheme): Promise<void> {
  await call("/api/display-theme", { method: "POST", body: JSON.stringify({ theme } satisfies server.DisplayThemeEdit) });
}

// The Mac's Cloud tab in Settings: the account this Mac is signed in to, a sign-in with GitHub's device flow
// (its code and page, then polled here until it ends), and sign out. Never on a remote device.
export async function getCloud(): Promise<CloudStatus> {
  return call("/api/cloud", {});
}

export async function signInToCloud(): Promise<CloudStatus> {
  return call("/api/cloud/sign-in", { method: "POST" });
}

export async function signOutOfCloud(): Promise<CloudStatus> {
  return call("/api/cloud/sign-out", { method: "POST" });
}

export async function getWorkers(): Promise<Workers> {
  return call("/api/workers", {});
}

// checkWorker runs a worker's readiness check: Check again, or the check before adding one.
export async function checkWorker(
  alias: string,
): Promise<Readiness> {
  return call("/api/worker/check", {
    method: "POST",
    body: JSON.stringify({ alias }),
  });
}

// addWorker adds a worker by its SSH alias; its two numbers are those suggested for its machine.
export async function addWorker(
  alias: string,
): Promise<Readiness> {
  return call("/api/workers", {
    method: "POST",
    body: JSON.stringify({ alias }),
  });
}

// connectWorker is Connect, for a machine added by its address: without hostKey it answers the machine's, to confirm;
// with the one confirmed it connects, and the machine is a worker once connected.
export async function connectWorker(machine: {
  name: string;
  address: string;
  user: string;
  port?: number;
  hostKey?: string;
}): Promise<WorkerConnect> {
  return call("/api/worker/connect", {
    method: "POST",
    body: JSON.stringify(machine),
  });
}

// addCloudWorker is Add cloud worker: Code Factory Cloud makes it, then it is checked; its card shows Creating,
// then Checking, then its readiness.
export async function addCloudWorker(name: string): Promise<Worker> {
  return call("/api/workers/cloud", {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

// editWorker changes a worker's two numbers: one left out keeps the one the server has, which may be newer than the page's.
export async function editWorker(
  alias: string,
  change: { sessionsAtOnce?: number; implementersAtOnce?: number },
): Promise<void> {
  await call("/api/worker", {
    method: "POST",
    body: JSON.stringify({ alias, ...change }),
  });
}

// setWorkerImplementers sets a worker's implementers at once alone, keeping its sessions at once: a suggestion accepted.
export async function setWorkerImplementers(alias: string, implementersAtOnce: number): Promise<void> {
  await call("/api/worker", {
    method: "POST",
    body: JSON.stringify({ alias, implementersAtOnce }),
  });
}

// dismissSuggestion hides the implementers at once suggested after a worker's jobs, until either of its numbers changes.
export async function dismissSuggestion(alias: string, implementers: number): Promise<void> {
  await call("/api/worker/suggestion/dismiss", {
    method: "POST",
    body: JSON.stringify({ alias, implementers }),
  });
}

// finishWorker is Finish: the worker's setup ends, and it takes jobs. Refused until it is ready.
export async function finishWorker(alias: string): Promise<void> {
  await call("/api/worker/finish", { method: "POST", body: JSON.stringify({ alias }) });
}

export async function removeWorker(alias: string): Promise<void> {
  await call("/api/worker/remove", {
    method: "POST",
    body: JSON.stringify({ alias }),
  });
}

// setMachineSessions sets the Mac's own sessions at once (0: no cap) and its implementers at once (0: the default),
// each when given: one left out keeps the one it has.
export async function setMachineSessions(change: { sessionsAtOnce?: number; implementersAtOnce?: number }): Promise<void> {
  const { sessionsAtOnce, implementersAtOnce } = change;
  await call("/api/machine", {
    method: "POST",
    body: JSON.stringify({ sessionsAtOnce, implementersAtOnce }),
  });
}

export async function getGuide(): Promise<Guide> {
  return call<Guide>("/api/guide", {});
}

// markGuideSeen is the guide's Go to the console: the page no longer opens on the guide by itself.
export async function markGuideSeen(): Promise<void> {
  await call("/api/guide/seen", { method: "POST", body: JSON.stringify({}) });
}

// NoToken: this browser has no token, or the server refused it. The page asks for the link again.
// NoToken is a 401: no token, or the wrong one. At the Internet level, where a passkey session stands in for the
// token, signIn is the page to sign in on again.
export class NoToken extends Error {
  constructor(readonly signIn?: string) {
    super("no token");
  }
}

// NoAnswer: Code Factory didn't answer, as it isn't running or can't be reached. Its message is for a button or a form;
// a read of the state that ends so has the page's own message (NoAnswer.tsx).
export class NoAnswer extends Error {
  constructor() {
    super("Code Factory didn't answer. Try again in a moment.");
  }
}

// STATE_MS is how long a read of the state may take. A Mac that fell asleep may never refuse the connection, so without
// it the console would go on showing what was there before.
const STATE_MS = 30_000;

export async function getState(signal?: AbortSignal): Promise<State> {
  const stop = new AbortController();
  const abort = () => stop.abort();
  signal?.addEventListener("abort", abort);
  let timer: number | undefined;
  const late = new Promise<never>((_, fail) => {
    timer = window.setTimeout(() => {
      fail(new NoAnswer());
      abort();
    }, STATE_MS);
  });
  try {
    return await Promise.race([call<State>("/api/state", { signal: stop.signal }), late]);
  } finally {
    window.clearTimeout(timer);
    signal?.removeEventListener("abort", abort);
  }
}

// startJob claims a queue item and starts its job, on the account named account ("" the default one) or, left out,
// the repo's, and on the worker named worker ("" the Mac) or, left out, the Mac. A refusal throws with the
// server's reason.
export async function startJob(
  repo: string,
  it: QueueItem,
  to: { account?: string; worker?: string; anyway?: boolean } = {},
): Promise<Job> {
  const body = {
    ...itemRequest(repo, it),
    ...(to.account === undefined ? {} : { account: to.account }),
    ...(to.worker === undefined ? {} : { worker: to.worker }),
    ...(to.anyway ? { anyway: true } : {}),
  };
  const r = await call<{ job: Job }>("/api/start", {
    method: "POST",
    body: JSON.stringify(body),
  });
  return r.job;
}

export async function addRepo(add: RepoAdd): Promise<void> {
  await call("/api/repos", { method: "POST", body: JSON.stringify(add) });
}

// getGitHubRepos lists the repos gh's sign-in on the Mac can push to, the last pushed to first, those the config has
// marked. It works with no config too. A list that couldn't be read throws what gh said. Aborting signal ends the reading.
export async function getGitHubRepos(signal?: AbortSignal): Promise<GitHubRepo[]> {
  return call<GitHubRepo[]>("/api/github-repos", { signal });
}

// getSetupDefaultAccount is the setup wizard's check of the default account (GET /api/setup/default-account):
// claude auth status run with CLAUDE_CONFIG_DIR unset, so the wizard can say whether claude's own login is signed in.
export async function getSetupDefaultAccount(): Promise<Account> {
  return call<Account>("/api/setup/default-account", {});
}

// getSetupClaudeFolders is the setup wizard's and Add account's look for Claude config folders: the .claude* folders in
// the home folder that claude has used as CLAUDE_CONFIG_DIR, leaving out ~/.claude (the default account) and those the
// config's accounts use. The Mac's alone (ADR 0009).
export async function getSetupClaudeFolders(): Promise<ClaudeFolder[]> {
  return call<ClaudeFolder[]>("/api/setup/claude-folders", {});
}

// getSetupMachine is what the setup wizard fills in the Mac's numbers with: those suggested for it, and from what; neither
// when its CPUs or memory can't be read.
export async function getSetupMachine(): Promise<MacSuggestion> {
  return call<MacSuggestion>("/api/setup/machine", {});
}

// finishSetup is the setup wizard's Finish setup (POST /api/setup): it writes the first config, the accounts, the
// repo and the Mac's numbers in one save (replacing an invalid file with startFresh). A refused account, folder or field throws the
// server's reason; nothing is written.
export async function finishSetup(setup: Setup): Promise<RepoAdded> {
  return call<RepoAdded>("/api/setup", {
    method: "POST",
    body: JSON.stringify(setup),
  });
}

// reloadConfig is the setup screen's Reload (POST /api/config/reload): the server reads the config file again and
// answers with the new config status. The file is never written.
export async function reloadConfig(): Promise<ConfigStatus> {
  return call<ConfigStatus>("/api/config/reload", {
    method: "POST",
    body: JSON.stringify({}),
  });
}

// Model is a model sessions start with: claude's alias for the latest Opus or Sonnet.
export type Model = State["defaultModel"];

// setDefaultModel sets the default model, which the repos with no model of their own follow.
export async function setDefaultModel(model: Model): Promise<void> {
  await call("/api/default-model", { method: "POST", body: JSON.stringify({ model }) });
}

// setSkipCloseTerminalConfirm sets whether closing a terminal goes without its dialog, on every device.
export async function setSkipCloseTerminalConfirm(skip: boolean): Promise<void> {
  await call("/api/skip-close-terminal-confirm", { method: "POST", body: JSON.stringify({ skip }) });
}

export async function editRepo(name: string, edit: RepoEdit): Promise<void> {
  await call("/api/repo", {
    method: "POST",
    body: JSON.stringify({ name, ...edit }),
  });
}

// FolderKind is which folder the picker is for: a repo's Folder, or an account's Config folder (whose picker shows
// hidden folders, and opens at the home folder when start doesn't exist).
export type FolderKind = "repo" | "config";

// chooseFolder shows the folder picker of kind on the server's Mac, opened at start when that folder exists. It
// resolves to the chosen folder's path, or null on Cancel; a failure throws its reason. Aborting signal ends the
// request, which closes the picker.
export async function chooseFolder(
  start?: string,
  kind: FolderKind = "repo",
  signal?: AbortSignal,
): Promise<string | null> {
  const r = await call<{ folder?: string; cancelled?: boolean }>(
    "/api/choose-folder",
    {
      method: "POST",
      body: JSON.stringify({ start: start ?? "", kind }),
      signal,
    },
  );
  return r.cancelled ? null : (r.folder ?? null);
}

// addAccount adds a named account (POST /api/accounts); a name the checks refuse, default, or a duplicate throws.
export async function addAccount(
  name: string,
  configDir: string,
): Promise<void> {
  await call("/api/accounts", {
    method: "POST",
    body: JSON.stringify({ name, configDir }),
  });
}

export async function editAccount(
  name: string,
  edit: AccountEdit,
): Promise<void> {
  await call("/api/account", {
    method: "POST",
    body: JSON.stringify({ name, ...edit }),
  });
}

// loginBody is a login call's body: the folder, and the worker it is on, if any.
function loginBody(configDir: string, worker?: string, more: Record<string, string> = {}): string {
  return JSON.stringify(worker ? { worker, configDir, ...more } : { configDir, ...more });
}

// startLogin is Sign in (POST /api/login): it starts claude auth login for configDir on the server, or on the worker,
// or rejoins the one running there already. The folder may start with ~; ~/.claude and "" are the default account's
// login.
export async function startLogin(configDir: string, worker?: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/login", {
    method: "POST",
    body: loginBody(configDir, worker),
  });
  return r.login;
}

// checkLogin is whether claude is signed in to configDir with claude.ai already (GET /api/login/check): Add account
// asks it before Sign in, so a folder already signed in is added signed in, with no sign-in.
export async function checkLogin(configDir: string): Promise<boolean> {
  const r = await call<{ signedIn: boolean }>(`/api/login/check?configDir=${encodeURIComponent(configDir)}`, {});
  return r.signedIn;
}

// getLogin is the login for configDir (on the worker, if any) as it stands now.
export async function getLogin(configDir: string, worker?: string): Promise<LoginState> {
  const w = worker ? `&worker=${encodeURIComponent(worker)}` : "";
  const r = await call<{ login: LoginState }>(
    `/api/login?configDir=${encodeURIComponent(configDir)}${w}`,
    {},
  );
  return r.login;
}

// sendLoginCode types the code claude.ai showed into the login waiting for it; none waiting throws.
export async function sendLoginCode(
  configDir: string,
  code: string,
  worker?: string,
): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/login/code", {
    method: "POST",
    body: loginBody(configDir, worker, { code }),
  });
  return r.login;
}

// cancelLogin kills the login running for configDir (on the worker, if any).
export async function cancelLogin(configDir: string, worker?: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/login/cancel", {
    method: "POST",
    body: loginBody(configDir, worker),
  });
  return r.login;
}

// startGitHubSignIn signs the worker in to GitHub (POST /api/worker/github), or rejoins its sign-in under way: the Mac's
// console only. Its code is entered at its url.
export async function startGitHubSignIn(alias: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/worker/github", { method: "POST", body: JSON.stringify({ alias }) });
  return r.login;
}

// startGitHubTokenSignIn signs the worker in to GitHub with a token in place of the code. The server gives it to gh there
// and keeps it nowhere.
export async function startGitHubTokenSignIn(alias: string, token: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/worker/github/token", { method: "POST", body: JSON.stringify({ alias, token }) });
  return r.login;
}

// getGitHubSignIn is the worker's GitHub sign-in as it stands now.
export async function getGitHubSignIn(alias: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>(`/api/worker/github?alias=${encodeURIComponent(alias)}`, {});
  return r.login;
}

// cancelGitHubSignIn ends the worker's GitHub sign-in, there too.
export async function cancelGitHubSignIn(alias: string): Promise<LoginState> {
  const r = await call<{ login: LoginState }>("/api/worker/github/cancel", { method: "POST", body: JSON.stringify({ alias }) });
  return r.login;
}

// startInstall runs the worker's install plan with this ID (POST /api/worker/install), or rejoins the install under way
// there: the Mac's console only. The server checks the machine first, and refuses a plan it no longer needs.
export async function startInstall(alias: string, plan: string, docker = false): Promise<Install> {
  const r = await call<{ install: Install }>("/api/worker/install", { method: "POST", body: JSON.stringify({ alias, plan, ...(docker && { docker }) }) });
  return r.install;
}

// getInstall is the worker's install as it stands now, or the last one that ran.
export async function getInstall(alias: string): Promise<Install> {
  const r = await call<{ install: Install }>(`/api/worker/install?alias=${encodeURIComponent(alias)}`, {});
  return r.install;
}

// cancelInstall ends the worker's install, there too.
export async function cancelInstall(alias: string): Promise<Install> {
  const r = await call<{ install: Install }>("/api/worker/install/cancel", { method: "POST", body: JSON.stringify({ alias }) });
  return r.install;
}

// checkDisplay looks at the worker for a wall display on its screen, changing nothing: what is missing, or the plan that
// sets it up. This and the calls below are the Mac's console only.
export async function checkDisplay(alias: string): Promise<DisplayCheck> {
  const r = await call<{ check: DisplayCheck }>("/api/worker/display/check", { method: "POST", body: JSON.stringify({ alias }) });
  return r.check;
}

// startDisplay runs the plan with this ID, which sets the worker's wall display up or removes it, or rejoins the run under
// way there. The server refuses a plan the machine changed under.
export async function startDisplay(alias: string, plan: string, choice: "set-up" | "remove"): Promise<Install> {
  const r = await call<{ install: Install }>("/api/worker/display", { method: "POST", body: JSON.stringify({ alias, plan, choice }) });
  return r.install;
}

// getDisplay is the last run on the worker's wall display as it stands now, and the plan that removes the display.
export async function getDisplay(alias: string): Promise<{ install: Install; remove: InstallPlan }> {
  return call(`/api/worker/display?alias=${encodeURIComponent(alias)}`, {});
}

// cancelDisplay ends the run on the worker's wall display, there too.
export async function cancelDisplay(alias: string): Promise<Install> {
  const r = await call<{ install: Install }>("/api/worker/display/cancel", { method: "POST", body: JSON.stringify({ alias }) });
  return r.install;
}

// getDisplayState asks the worker whether its wall display's browser runs.
export async function getDisplayState(alias: string): Promise<DisplayState> {
  const r = await call<{ state: DisplayState }>(`/api/worker/display/state?alias=${encodeURIComponent(alias)}`, {});
  return r.state;
}

// aboutMachine is a call about a worker's capacity test, or, for the alias "", the Mac's, whose calls name no machine.
const aboutMachine = (alias: string, what = ""): [string, RequestInit] => [
  `/api/${alias ? "worker" : "machine"}/capacity${what}`,
  { method: "POST", body: JSON.stringify(alias ? { alias } : {}) },
];

// startCapacityTest tests how many copies of Code Factory's own workload the worker, or the Mac (""), keeps up with, or
// rejoins the test under way there: the Mac's console only. Refused while the machine has jobs or open terminals.
export async function startCapacityTest(alias: string): Promise<CapacityTest> {
  const r = await call<{ test: CapacityTest }>(...aboutMachine(alias));
  return r.test;
}

// getCapacityTest is the machine's capacity test as it stands now, or the last one that ran.
export async function getCapacityTest(alias: string): Promise<CapacityTest> {
  const r = await call<{ test: CapacityTest }>(alias ? `/api/worker/capacity?alias=${encodeURIComponent(alias)}` : "/api/machine/capacity", {});
  return r.test;
}

// cancelCapacityTest ends the machine's capacity test, and removes what it left there.
export async function cancelCapacityTest(alias: string): Promise<CapacityTest> {
  const r = await call<{ test: CapacityTest }>(...aboutMachine(alias, "/cancel"));
  return r.test;
}

// dismissCapacityTest forgets the machine's last capacity test, with what it suggests.
export async function dismissCapacityTest(alias: string): Promise<void> {
  await call(...aboutMachine(alias, "/dismiss"));
}

// removeAccount takes a named account out; while repos use it, that throws naming them.
export async function removeAccount(name: string): Promise<void> {
  await call("/api/account/remove", {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

// removeRepo takes a repo out of the config: its Auto goes off, its skips stay, its running jobs carry on. A
// refusal throws.
export async function removeRepo(name: string): Promise<void> {
  await call("/api/remove-repo", {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

// createLabel creates a repo's missing label on GitHub, in its role's colour and description. A refusal throws.
export async function createLabel(repo: string, name: string): Promise<void> {
  await call("/api/labels", {
    method: "POST",
    body: JSON.stringify({ repo, name }),
  });
}

// skipItem holds a queue item back until unskipItem; only code-factory's state file keeps it.
export async function skipItem(repo: string, it: QueueItem): Promise<void> {
  await call("/api/skip", {
    method: "POST",
    body: JSON.stringify(itemRequest(repo, it)),
  });
}

export async function unskipItem(repo: string, it: QueueItem): Promise<void> {
  await call("/api/unskip", {
    method: "POST",
    body: JSON.stringify(itemRequest(repo, it)),
  });
}

// stopJob kills a job's window and releases its claims; its worktree and branch stay. A refusal throws.
export async function stopJob(id: string): Promise<Job> {
  const r = await call<{ job: Job }>("/api/stop", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
  return r.job;
}

// resumeJob has a failed or stopped job go on in its own session, its issues claimed again; it is working then. One that
// can't be resumed stays as it was, and why throws.
export async function resumeJob(id: string): Promise<Job> {
  const r = await call<{ job: Job }>("/api/resume", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
  return r.job;
}

// dismissJob takes a finished job (failed, stopped or merged) off the Jobs list for good; its worktree and branch
// stay, and it still counts towards the failed-jobs pause. A running job is refused, and that throws.
export async function dismissJob(id: string): Promise<void> {
  await call("/api/dismiss", { method: "POST", body: JSON.stringify({ id }) });
}

// clearFinished is Clear finished: it dismisses every finished job.
export async function clearFinished(): Promise<void> {
  await call("/api/clear-finished", {
    method: "POST",
    body: JSON.stringify({}),
  });
}

// setAuto turns a repo's Auto on or off; turning it on lifts a pause for failed jobs.
export async function setAuto(repo: string, on: boolean): Promise<void> {
  await call("/api/auto", {
    method: "POST",
    body: JSON.stringify({ repo, on }),
  });
}

// refreshFromGitHub is the Repos view's refresh icon: it makes a pass now (every repo's queue and triage queue read
// from GitHub, merged pull requests noticed, Auto) and resolves once a pass begun no earlier than the call has finished,
// with when the queues were read. A pass already under way is waited for, not doubled.
export async function refreshFromGitHub(): Promise<{ queuesReadAt?: string }> {
  return call<{ queuesReadAt?: string }>("/api/refresh", { method: "POST", body: JSON.stringify({}) });
}

// setPaused turns the global Pause on or off.
export async function setPaused(on: boolean): Promise<void> {
  await call("/api/pause", { method: "POST", body: JSON.stringify({ on }) });
}

// mergeJob is the Merge click: it types /code-factory:merge into the job's session. A refusal throws.
export async function mergeJob(id: string): Promise<Job> {
  const r = await call<{ job: Job }>("/api/merge", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
  return r.job;
}

// mergeFromTerminal is the Merge click in a review terminal: it types /code-factory:merge and the pull
// request's number into its session. A refusal throws.
export async function mergeFromTerminal(id: string): Promise<void> {
  await call("/api/merge", { method: "POST", body: JSON.stringify({ terminal: id }) });
}

// closeBuilt is Close on a job with nothing to build: it closes the issues its session says are already built, numbers
// being those the button named, and ends the job. A refusal, GitHub's of any part included, throws.
export async function closeBuilt(id: string, numbers: number[]): Promise<Job> {
  const r = await call<{ job: Job }>("/api/close-built", { method: "POST", body: JSON.stringify({ id, numbers }) });
  return r.job;
}

// endJob is End job on a job with nothing to build: it releases its claims and ends it, closing no issue.
export async function endJob(id: string): Promise<Job> {
  const r = await call<{ job: Job }>("/api/end-job", { method: "POST", body: JSON.stringify({ id }) });
  return r.job;
}

// openTerminal opens a blank terminal: a shell in a repo's checkout, a Claude in a worktree of its own, on the worker
// picked (left out: the Mac). A refusal (the repo's folder missing, no worktree could be made, the worker
// unreachable or, for a Claude, not ready) throws.
export async function openTerminal(
  repo: string,
  kind: BlankTerminal["kind"],
  worker?: string,
): Promise<BlankTerminal> {
  const r = await call<{ terminal: BlankTerminal }>("/api/terminal", {
    method: "POST",
    body: JSON.stringify({ repo, kind, worker }),
  });
  return r.terminal;
}

// startTriage is Start triage: the issue's triage terminal, a Claude Code session whose first prompt is /triage <n>.
// The server answers the one already open for the issue, an explain terminal too, on any machine, rather than open a
// second; a new one opens on the worker picked (left out: the Mac).
export async function startTriage(
  repo: string,
  issue: number,
  worker?: string,
): Promise<BlankTerminal> {
  const r = await call<{ terminal: BlankTerminal }>("/api/terminal", {
    method: "POST",
    body: JSON.stringify({ repo, kind: "claude", issue, worker }),
  });
  return r.terminal;
}

// startExplain is Explain: the issue's explain terminal, a Claude Code session that starts by explaining it. list is the
// section its row is in, which the server keeps with the terminal. As with startTriage, and either answers the other's.
export async function startExplain(repo: string, issue: number, list: "human" | "waiting", worker?: string): Promise<BlankTerminal> {
  const r = await call<{ terminal: BlankTerminal }>("/api/terminal", {
    method: "POST",
    body: JSON.stringify({ repo, kind: "claude", issue, explain: list, worker }),
  });
  return r.terminal;
}

// startReview is Review: the pull request's review terminal, a Claude Code session on its branch (a fork's only as a
// diff, from the default branch) that starts by reviewing
// it, or with fix Review & fix: it also fixes what it finds and pushes that to the branch. As with startTriage, the server answers the one already open for it, on any machine; a new one opens on the worker
// picked (left out: the Mac). A refusal (closed since, a fix of a fork's, its branch gone, or for a fix checked out elsewhere) throws.
export async function startReview(repo: string, pullRequest: number, fix: boolean, worker?: string): Promise<BlankTerminal> {
  const r = await call<{ terminal: BlankTerminal }>("/api/terminal", {
    method: "POST",
    body: JSON.stringify({ repo, kind: "claude", pullRequest, fix: fix || undefined, worker }),
  });
  return r.terminal;
}

// REMOTE_CONTROL_LIST is the Claude app's list of Remote Control sessions: Open in Claude's link until (or unless) the
// server finds the window's own session.
export const REMOTE_CONTROL_LIST = "https://claude.ai/code";

// getRemoteControl is the Remote Control link of a job's Claude window or a blank Claude terminal's: its
// session in the Claude app, or the session list when the server can't find it.
export async function getRemoteControl(of: { job: string } | { terminal: string }): Promise<string> {
  const q = "job" in of ? `job=${encodeURIComponent(of.job)}` : `terminal=${encodeURIComponent(of.terminal)}`;
  const r = await call<{ url: string }>(`/api/remote-control?${q}`, { method: "GET" });
  return r.url || REMOTE_CONTROL_LIST;
}

// closeTerminal kills a blank terminal's window.
export async function closeTerminal(id: string): Promise<void> {
  await call("/api/terminal/close", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
}

// updateNow is the Update button: brew upgrade --cask code-factory, then a restart; the state's update follows it.
export async function updateNow(): Promise<VersionInfo> {
  return call<VersionInfo>("/api/update", {
    method: "POST",
    body: JSON.stringify({}),
  });
}

// addImage puts an image on the machine of a Claude window code-factory opened (a job's, or a blank terminal's), and
// answers its path there, which Claude Code takes as the image once it is pasted into its prompt.
// One that takes longer than ADD_IMAGE_MS is given up, so a stalled connection doesn't hold up the window's others.
export async function addImage(to: { job: string } | { terminal: string }, image: Blob): Promise<string> {
  try {
    const signal = AbortSignal.timeout(ADD_IMAGE_MS);
    const r = await call<{ path: string }>(`/api/image?${new URLSearchParams(to)}`, { method: "POST", body: image, signal });
    return r.path;
  } catch (e) {
    if (e instanceof DOMException && e.name === "TimeoutError") throw new Error("it took too long to send");
    throw e;
  }
}

const ADD_IMAGE_MS = 120_000;

async function call<T>(path: string, init: RequestInit): Promise<T> {
  // With no token the call goes only over https, where the Internet level's passkey session cookie signs it in. Over
  // http nothing can sign it in, and the LAN level counts it as a wrong token: polling would block this address.
  const t = token();
  if (!t && !passkeySessionMayExist()) throw new NoToken();
  const headers: Record<string, string> = { Accept: "application/json" };
  if (t) headers.Authorization = `Bearer ${t}`;
  if (init.body !== undefined) headers["Content-Type"] = init.body instanceof Blob ? init.body.type || "application/octet-stream" : "application/json";
  // The network's own error, whatever its words, is no answer; a call given up by its signal keeps the signal's.
  const lost = (err: unknown): never => {
    throw init.signal?.aborted ? err : new NoAnswer();
  };
  const r = await fetch(path, { ...init, headers }).catch(lost);
  const data = json(await r.text().catch(lost));
  if (r.status === 401) {
    const signIn =
      typeof data === "object" && data && "signIn" in data
        ? String(data.signIn)
        : undefined;
    throw new NoToken(signIn);
  }
  if (!r.ok) {
    const msg =
      typeof data === "object" && data && "error" in data
        ? String(data.error)
        : undefined;
    if (typeof data === "object" && data && "limitedUntil" in data) throw new Error(limitSays(String(data.limitedUntil)));
    if (msg === undefined && gatewayStatus(r.status)) throw new NoAnswer();
    throw new Error(msg ?? `HTTP ${r.status}`);
  }
  return data as T;
}

// gatewayStatus is whether a tunnel or proxy in front of Code Factory answers with status when it can't reach it: 502, 503,
// 504, or Cloudflare's 52x and 530. Code Factory answers with some of them too, always as {"error": reason}. The service
// worker tells them apart the same way (web/public/sw.js, fromGateway).
const gatewayStatus = (status: number) => (status >= 502 && status <= 504) || (status >= 520 && status <= 530);

function json(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return {};
  }
}
