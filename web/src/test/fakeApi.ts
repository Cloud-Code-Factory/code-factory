import { vi } from "vitest";
import { type Account, type AccountEdit, type BlankTerminal, type CapacityTest, type ClaudeFolder, type CloudStatus, type ConfigStatus, type DisplayCheck, type DisplayLinksSent, type DisplayState, type DisplayTheme, type Guide, type Install, type InstallPlan, type Job, type LoginState, type MacSuggestion, type NightHoursEdit, numbers, type Passkey, type QueueItem, type RemoteAccess, type RemoteSettings, type RepoAdd, type RepoEdit, type RepoState, type Setup, type State, type Readiness, type WorkerConnect, type Workers } from "../api";
import { account as accountOf, job as jobOf, repo as repoOf, state as stateOf, terminal as terminalOf, workers as workersOf } from "./builders";
import type { Refusal } from "./refusals";

// A fake of code-factory's HTTP API, installed as the page's fetch. It answers as the Go server does: 401 without
// the token, the state it is given, and records every call. Add routes here as the server grows them.
//
// It doesn't decide when to refuse (ADR 0011): a call succeeds, with only the effects a test needs to render the next
// state, unless the test gives its refusal option a recording of the server's own (test/refusals.ts), such as
// api.stopRefusal = refusals.stopNotRunning.
export const FAKE_TOKEN = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

export interface FakeCall {
  method: string;
  path: string;
  token: string | null;
  body?: unknown;
}

// HeldRead is one read of the state a test holds (holdNextRead).
export interface HeldRead {
  asked: boolean; // the page has made the read
  answer: () => void; // answers it with the state as it was when it was asked for
  fail: (r: Refusal & { signIn?: string }) => void; // answers it with this instead; a 401 is "no token"
}

export interface FakeApi {
  calls: FakeCall[];
  state: State;
  fail?: { status: number; error: string }; // every authorised call answers this instead
  // What POST /api/start answers instead of starting the job (a refusal, a failed sign-in check, which lists the
  // failed job too).
  startRefusal?: Refusal & { job?: Job; limitedUntil?: string };
  // What POST /api/stop answers instead of stopping the job.
  stopRefusal?: Refusal;
  // What POST /api/dismiss answers instead of dismissing the job.
  dismissRefusal?: Refusal;
  // What POST /api/resume answers instead of resuming the job.
  resumeRefusal?: Refusal;
  // What POST /api/merge answers instead of starting the merge.
  mergeRefusal?: Refusal;
  // What POST /api/close-built answers instead of closing the issues already built.
  closeBuiltRefusal?: Refusal;
  // What POST /api/terminal answers instead of opening a blank terminal.
  terminalRefusal?: Refusal;
  // What POST /api/default-model answers instead of saving it.
  defaultModelRefusal?: Refusal;
  // What POST /api/repo answers instead of saving the edit.
  repoRefusal?: Refusal;
  // What POST /api/repos answers instead of adding the repo.
  addRepoRefusal?: Refusal;
  // What GET /api/github-repos lists: the repos gh's sign-in can push to, the last pushed to first. Those in the state's
  // repos are marked as added, as the server does.
  gitHubRepos: string[];
  // What it answers instead: a list that couldn't be read.
  gitHubReposRefusal?: Refusal;
  // When given, GET /api/github-repos waits until it resolves.
  holdGitHubRepos?: Promise<void>;
  // What POST /api/setup answers instead of writing the first config.
  setupRefusal?: Refusal;
  // What POST /api/accounts answers instead of adding the account.
  addAccountRefusal?: Refusal;
  // What POST /api/account answers instead of saving the edit.
  accountRefusal?: Refusal;
  // What POST /api/account/remove answers instead of removing the account.
  removeAccountRefusal?: Refusal;
  // What POST /api/night-hours answers instead of saving them.
  nightHoursRefusal?: Refusal;
  // What POST /api/remote-access answers instead of applying or proposing the change.
  remoteRefusal?: Refusal;
  // What the Workers POSTs (/api/workers, /api/workers/cloud, /api/worker, /api/worker/remove, /api/machine) answer
  // instead of saving. Add cloud worker adds the worker Creating: a test moves it on by changing api.workers.
  workerRefusal?: Refusal;
  // What POST /api/choose-folder answers: the folder chosen, Cancel, or a failure (500 by default: nothing chosen).
  folderPick?: { folder: string } | { cancelled: true } | { status: number; error: string };
  // When given, the picker stays open (the answer waits) until it resolves.
  folderPickOpen?: Promise<void>;
  // Requests held open, by path: a POST to one of these paths waits until its promise resolves, then answers.
  hold: Record<string, Promise<void>>;
  // When given, GET /api/state (the page's load) waits until it resolves.
  holdState?: Promise<void>;
  // holdNextRead keeps the next GET /api/state open, on its own, until the test answers or fails it: later reads
  // are answered as usual, so a test can have the answers arrive in any order.
  holdNextRead: () => HeldRead;
  // When given, GET /api/cloud (the Code Factory Cloud section's status) waits until it resolves.
  holdCloud?: Promise<void>;
  // When given, GET /api/workers waits until it resolves.
  holdWorkers?: Promise<void>;
  // When given, GET /api/guide (the getting-started guide's checklist) waits until it resolves.
  holdGuide?: Promise<void>;
  // GET /api/setup/machine answers once this resolves.
  holdMacSuggestion?: Promise<void>;
  // What GET /api/guide answers instead of the checklist.
  guideRefusal?: Refusal;
  // What GitHub holds now for each repo's queue (by repo name), read into the state by POST /api/refresh, which also
  // sets the state's queuesReadAt to now; left out: the queues as they are.
  onGitHub?: Record<string, RepoState["queue"]>;
  // What POST /api/refresh answers instead of making the pass.
  refreshRefusal?: Refusal;
  // What the config file holds when POST /api/config/reload reads it again; left out: the same as now.
  reloadsTo?: { config: ConfigStatus; repos?: RepoState[] };
  // What POST /api/remove-repo answers instead of removing the repo.
  removeRefusal?: Refusal;
  // What GET /api/guide finds: the accounts (by name, "" the default) with mattpocock-skills installed, and the repos
  // whose checkout is set up for the skills. Missing labels come from the state's repos, as the server's do.
  guide: { installed: Record<string, boolean>; setUp: Record<string, boolean> };
  // Why Finish setup couldn't set Open at login; left out: it could.
  openAtLoginError?: string;
  // What GET /api/setup/default-account finds; left out: signed in, on no plan in particular.
  defaultAccount?: Account;
  // What GET /api/setup/claude-folders finds; left out: none.
  claudeFolders?: ClaudeFolder[];
  // What it answers instead: a look that failed.
  claudeFoldersRefusal?: Refusal;
  // The Internet level's passkeys (GET /api/passkeys), and the hostname it listens by; Revoke removes one.
  passkeys: Passkey[];
  internetHostname: string;
  // The signed-in passkey's push notifications (GET /api/push): the public key a device subscribes with, and the
  // endpoints of its devices' subscriptions; a browser's are on when its endpoint is one.
  push: { publicKey: string; endpoints: string[] };
  // The Remote access settings (GET /api/remote-access). POST applies a narrowing change to them, and makes any other
  // the pending change, as the server does; a test confirms or declines one by changing these itself.
  remoteAccess: RemoteAccess;
  // Settings' Workers (GET /api/workers), changed by the POSTs. A check answers readiness[alias], or Unreachable for
  // an alias it hasn't got.
  workers: Workers;
  readiness: Record<string, Readiness>;
  // What POST /api/worker/connect answers once the host key it showed (FAKE_HOST_KEY) is confirmed, until left out: the
  // machine becomes a worker. A name in workers.aliases answers alias.
  connects?: WorkerConnect;
  // Where a request with no token is sent to sign in, as the Internet level answers one with no passkey session.
  signIn?: string;
  // The Sign in logins, by config folder ("" the default account), as GET /api/login answers them; a worker's by
  // loginKey(worker, folder). POST /api/login starts one (waiting, with FAKE_LOGIN_URL) unless one runs; loginRefusal
  // makes it fail with that error instead. A code signs it in (the account with that folder then shows signed in, here
  // or in the worker's readiness) unless it is "bad#code", as claude refuses one; loginRuns counts starts.
  logins: Record<string, LoginState>;
  loginRuns: number;
  loginRefusal?: string;
  // loginChecks keeps a login a good code signed in checking (claude exited signed in; the account is being checked)
  // until it is false again: the next GET /api/login then finishes it.
  loginChecks?: boolean;
  // Workers' GitHub sign-ins, by alias, as GET /api/worker/github answers them. POST /api/worker/github starts one
  // (waiting, with FAKE_GITHUB_CODE), and githubApproves is the login that then enters the code at GitHub: the next read
  // finishes it, and the worker's readiness has the login.
  githubSignIns: Record<string, LoginState>;
  githubApproves?: string;
  // Workers' installs, by alias, as GET /api/worker/install answers them: a test sets how far one is. POST
  // /api/worker/install starts one of the plan named, unless it isn't the one the worker's tools step has now.
  installs: Record<string, Install>;
  // Workers' wall displays, by alias: what a check finds, how the browser is, and the run as GET /api/worker/display
  // answers it, which a test sets the progress of. Sending the display link answers displayLinksSent.
  displayChecks: Record<string, DisplayCheck>;
  displayStates: Record<string, DisplayState>;
  displayRuns: Record<string, Install>;
  displayLinksSent: DisplayLinksSent;
  // What GET /api/setup/machine suggests for the Mac: nothing, unless a test says so.
  macSuggestion: MacSuggestion;
  // Workers' capacity tests, by alias ("" the Mac's), as GET /api/worker/capacity answers them: a test sets how far one is.
  capacity: Record<string, CapacityTest>;
  // githubRefuses is why a sign-in with a token fails; left out, it waits for githubApproves.
  githubRefuses?: string;
  // The config folders claude is signed in to already, as GET /api/login/check finds them; a login signed in
  // here counts too. Left out: none.
  signedInFolders?: string[];
  // The Remote Control links GET /api/remote-control answers, by "job:<id>" or "terminal:<id>"; any other
  // job or Claude terminal answers the session list, https://claude.ai/code.
  remoteControl?: Record<string, string>;
  // The Mac's Code Factory Cloud section (GET /api/cloud). POST /api/cloud/sign-in starts a pending sign-in (GitHub's
  // code and page); a test finishes it by changing this itself. POST /api/cloud/sign-out signs out, turning the Relay
  // level off first as the server does (LAN + Relay to LAN, Relay to off).
  cloud: CloudStatus;
}

// FAKE_LOGIN_URL is the sign-in link the fake API's logins give.
export const FAKE_LOGIN_URL = "https://claude.ai/oauth/authorize?code=true&client_id=fake";

// FAKE_GITHUB_CODE is the one-time code of the fake API's GitHub sign-ins.
export const FAKE_GITHUB_CODE = "ABCD-1234";

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

// refused is the answer to a call a test refuses, with the server's recording.
function refused(r: Refusal): Response {
  return json(r.status, { error: r.error });
}

// installFakeApi installs the fake with the state given, built with the test builders' state (test/builders.ts): what
// the test leaves out is as the server sends it with nothing to say.
export function installFakeApi(state: Partial<State> = {}): FakeApi {
  const heldReads: ((asked: State) => Promise<Response>)[] = [];
  const api: FakeApi = {
    calls: [],
    holdNextRead: () => {
      let settle!: (answer: (asked: State) => Response) => void;
      const settled = new Promise<(asked: State) => Response>((r) => (settle = r));
      const read: HeldRead = {
        asked: false,
        answer: () => settle((asked) => json(200, asked)),
        fail: ({ status, ...body }) => settle(() => json(status, body)),
      };
      heldReads.push(async (asked) => {
        read.asked = true;
        return (await settled)(asked);
      });
      return read;
    },
    hold: {},
    logins: {},
    githubSignIns: {},
    installs: {},
    macSuggestion: {},
    gitHubRepos: [],
    capacity: {},
    displayChecks: {},
    displayStates: {},
    displayRuns: {},
    displayLinksSent: { sent: [], failed: [] },
    loginRuns: 0,
    guide: { installed: {}, setUp: {} },
    passkeys: [],
    internetHostname: "cf.example.net",
    push: { publicKey: "BPublicVapidKey", endpoints: [] },
    remoteAccess: {
      settings: { level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false,
      canEdit: true,
      pending: null,
      passkeys: 0,
      approvedPasskeys: 0,
      internet: false,
      relay: { state: "" },
    },
    workers: workersOf(),
    readiness: {},
    cloud: { signedIn: false, accountPage: "https://cloud.example.net/account" },
    state: stateOf(state),
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "http://127.0.0.1:7390");
      const headers = new Headers(init?.headers);
      const token = headers.get("Authorization")?.replace(/^Bearer /, "") ?? null;
      const method = init?.method ?? "GET";
      const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      api.calls.push(body === undefined ? { method, path: url.pathname, token } : { method, path: url.pathname, token, body });
      if (token !== FAKE_TOKEN) {
        if (api.signIn) return json(401, { error: "no passkey session, or it ended", signIn: api.signIn });
        return json(401, { error: "no token or the wrong one: open the link Code Factory printed when it started" });
      }
      if (method === "POST" && url.pathname in api.hold) await api.hold[url.pathname];
      const held = method === "GET" && url.pathname === "/api/state" ? heldReads.shift() : undefined;
      if (held) return held(api.state);
      if (method === "GET" && url.pathname === "/api/state" && api.holdState) await api.holdState;
      if (method === "GET" && url.pathname === "/api/cloud" && api.holdCloud) await api.holdCloud;
      if (method === "GET" && url.pathname === "/api/workers" && api.holdWorkers) await api.holdWorkers;
      if (method === "GET" && url.pathname === "/api/setup/machine" && api.holdMacSuggestion) await api.holdMacSuggestion;
      if (method === "GET" && url.pathname === "/api/guide" && api.holdGuide) await api.holdGuide;
      if (method === "GET" && url.pathname === "/api/github-repos" && api.holdGitHubRepos) await api.holdGitHubRepos;
      if (api.fail) return json(api.fail.status, { error: api.fail.error });
      if (method === "GET" && url.pathname === "/api/state") return json(200, api.state);
      if (method === "POST" && url.pathname === "/api/start") return start(api, body as ItemRequest);
      if (method === "POST" && url.pathname === "/api/skip") return skip(api, body as ItemRequest);
      if (method === "POST" && url.pathname === "/api/unskip") return unskip(api, body as ItemRequest);
      if (method === "POST" && url.pathname === "/api/stop") return stop(api, body as { id: string });
      if (method === "POST" && url.pathname === "/api/resume") return resume(api, body as { id: string });
      if (method === "POST" && url.pathname === "/api/dismiss") return dismiss(api, body as { id: string });
      if (method === "POST" && url.pathname === "/api/clear-finished") return clearFinished(api);
      if (method === "POST" && url.pathname === "/api/auto") return auto(api, body as { repo: string; on: boolean });
      if (method === "POST" && url.pathname === "/api/pause") return pause(api, body as { on: boolean });
      if (method === "POST" && url.pathname === "/api/refresh") return refresh(api);
      if (method === "POST" && url.pathname === "/api/merge") return merge(api, body as { id: string; terminal?: string });
      if (method === "POST" && url.pathname === "/api/close-built") return closeBuilt(api, body as { id: string; numbers: number[] });
      if (method === "POST" && url.pathname === "/api/end-job") return endNothing(api, body as { id: string }, []);
      if (method === "POST" && url.pathname === "/api/repo") return editRepo(api, body as RepoEdit & { name: string });
      if (method === "POST" && url.pathname === "/api/default-model") {
        if (api.defaultModelRefusal) return refused(api.defaultModelRefusal);
        api.state = { ...api.state, defaultModel: (body as { model: State["defaultModel"] }).model };
        return json(200, body);
      }
      if (method === "POST" && url.pathname === "/api/skip-close-terminal-confirm") {
        api.state = { ...api.state, skipCloseTerminalConfirm: (body as { skip: boolean }).skip };
        return json(200, body);
      }
      if (method === "POST" && url.pathname === "/api/repos") return addRepo(api, body as RepoAdd);
      if (method === "GET" && url.pathname === "/api/github-repos") {
        if (api.gitHubReposRefusal) return refused(api.gitHubReposRefusal);
        const added = new Set(api.state.repos.map((r) => r.name.toLowerCase()));
        return json(200, api.gitHubRepos.map((name) => ({ name, added: added.has(name.toLowerCase()) })));
      }
      if (method === "POST" && url.pathname === "/api/choose-folder") return chooseFolder(api);
      if (method === "POST" && url.pathname === "/api/terminal") return openTerminal(api, body as { repo: string; kind: BlankTerminal["kind"]; issue?: number; pullRequest?: number; worker?: string });
      if (method === "GET" && url.pathname === "/api/remote-control") {
        const job = url.searchParams.get("job");
        const key = job ? `job:${job}` : `terminal:${url.searchParams.get("terminal") ?? ""}`;
        return json(200, { url: api.remoteControl?.[key] ?? "https://claude.ai/code" });
      }
      if (method === "POST" && url.pathname === "/api/terminal/close") return closeTerminal(api, body as { id: string });
      if (method === "POST" && url.pathname === "/api/accounts") return addAccount(api, body as { name: string; configDir: string });
      if (method === "POST" && url.pathname === "/api/account") return editAccount(api, body as AccountEdit & { name: string });
      if (method === "POST" && url.pathname === "/api/account/remove") return removeAccount(api, body as { name: string });
      if (method === "POST" && url.pathname === "/api/setup") return finishSetup(api, body as Setup);
      if (method === "POST" && url.pathname === "/api/config/reload") return reloadConfig(api);
      if (method === "POST" && url.pathname === "/api/remove-repo") return removeRepo(api, body as { name: string });
      if (method === "GET" && url.pathname === "/api/setup/default-account")
        return json(200, api.defaultAccount ?? accountOf());
      if (method === "GET" && url.pathname === "/api/setup/claude-folders")
        return api.claudeFoldersRefusal ? refused(api.claudeFoldersRefusal) : json(200, api.claudeFolders ?? []);
      if (method === "POST" && url.pathname === "/api/login") return startLogin(api, body as LoginRequest);
      if (method === "GET" && url.pathname === "/api/login")
        return json(200, { login: readLogin(api, url.searchParams.get("configDir") ?? "", url.searchParams.get("worker") ?? "") });
      if (method === "POST" && url.pathname === "/api/login/code") return loginCode(api, body as LoginRequest & { code: string });
      if (method === "GET" && url.pathname === "/api/login/check") return json(200, { signedIn: folderSignedIn(api, url.searchParams.get("configDir") ?? "") });
      if (method === "POST" && url.pathname === "/api/login/cancel") return cancelLogin(api, body as LoginRequest);
      if (method === "POST" && url.pathname === "/api/worker/github") return startGitHubSignIn(api, body as { alias: string });
      if (method === "POST" && url.pathname === "/api/worker/github/token") return startGitHubTokenSignIn(api, body as { alias: string; token: string });
      if (method === "GET" && url.pathname === "/api/worker/github") return gitHubSignIn(api, url.searchParams.get("alias") ?? "");
      if (method === "POST" && url.pathname === "/api/worker/github/cancel") return cancelGitHubSignIn(api, body as { alias: string });
      if (method === "GET" && url.pathname === "/api/setup/machine") return json(200, api.macSuggestion);
      if (url.pathname.startsWith("/api/worker/capacity") || url.pathname.startsWith("/api/machine/capacity")) return capacityCall(api, method, url, body as CapacityReq);
      if (url.pathname.startsWith("/api/worker/display")) return displayCall(api, method, url, body as DisplayReq);
      if (method === "POST" && url.pathname === "/api/display-link/send") {
        const { sent } = api.displayLinksSent;
        api.remoteAccess = { ...api.remoteAccess, oldDisplays: api.remoteAccess.oldDisplays?.filter((w) => !sent.includes(w)) };
        return json(200, api.displayLinksSent);
      }
      if (method === "POST" && url.pathname === "/api/worker/install") return startInstall(api, body as { alias: string; plan: string; docker?: boolean });
      if (method === "GET" && url.pathname === "/api/worker/install")
        return json(200, { install: api.installs[url.searchParams.get("alias") ?? ""] ?? { phase: "", runs: [] } });
      if (method === "POST" && url.pathname === "/api/worker/install/cancel") return cancelInstall(api, body as { alias: string });
      if (method === "GET" && url.pathname === "/api/guide" && api.guideRefusal) return refused(api.guideRefusal);
      if (method === "GET" && url.pathname === "/api/guide") return json(200, guide(api));
      if (method === "POST" && url.pathname === "/api/guide/seen") {
        api.state = { ...api.state, guideSeen: true };
        return json(200, { guideSeen: true });
      }
      if (method === "GET" && url.pathname === "/api/passkeys") return json(200, { hostname: api.internetHostname, passkeys: api.passkeys });
      if (method === "POST" && url.pathname === "/api/passkeys/enroll") {
        const link = `https://${api.internetHostname}/enroll#00112233445566778899aabbccddeeff`;
        return json(200, { link, qr: `<svg xmlns="http://www.w3.org/2000/svg"></svg>`, expires: "2026-12-18T12:05:00Z" });
      }
      if (method === "POST" && url.pathname === "/api/passkeys/revoke") {
        const { id } = body as { id: string };
        api.passkeys = api.passkeys.filter((p) => p.id !== id);
        return json(200, { ok: true });
      }
      if (method === "POST" && url.pathname === "/api/passkeys/signout") {
        const { id } = body as { id: string };
        api.passkeys = api.passkeys.map((p) => (p.id === id ? { ...p, push: [] } : p));
        return json(200, { ok: true });
      }
      // Sign out: the Internet level's own passkey session.
      if (method === "POST" && url.pathname === "/api/passkey/signout") return json(200, { ok: true });
      if (url.pathname.startsWith("/api/push")) {
        const endpoint = (body as { endpoint?: string } | undefined)?.endpoint ?? "";
        if (method === "GET" && url.pathname === "/api/push") {
          const mine = url.searchParams.get("endpoint") ?? "";
          return json(200, { publicKey: api.push.publicKey, on: mine !== "" && api.push.endpoints.includes(mine) });
        }
        if (method === "POST" && url.pathname === "/api/push/subscribe") {
          api.push = { ...api.push, endpoints: [...api.push.endpoints.filter((e) => e !== endpoint), endpoint] };
          return json(200, { on: true });
        }
        if (method === "POST" && url.pathname === "/api/push/unsubscribe") {
          api.push = { ...api.push, endpoints: api.push.endpoints.filter((e) => e !== endpoint) };
          return json(200, { on: false });
        }
      }
      if (method === "POST" && url.pathname === "/api/update") {
        const u = api.state.update!;
        api.state = { ...api.state, update: { ...u, upgrade: { state: "running" } } };
        return json(202, api.state.update);
      }
      if (method === "GET" && url.pathname === "/api/version") return json(200, api.state.update);
      if (method === "GET" && url.pathname === "/api/remote-access") return json(200, api.remoteAccess);
      if (method === "POST" && url.pathname === "/api/display-token") {
        const { settings, displayTokenMade } = api.remoteAccess;
        const pending = { id: `c${api.calls.length}`, from: settings, to: settings, display: displayTokenMade ? ("replace" as const) : ("create" as const) };
        api.remoteAccess = { ...api.remoteAccess, pending };
        return json(200, { pending });
      }
      if (method === "POST" && url.pathname === "/api/display-token/revoke") {
        const { pending } = api.remoteAccess;
        api.remoteAccess = { ...api.remoteAccess, displayTokenMade: undefined, pending: pending && "display" in pending ? null : pending };
        return json(200, {});
      }
      if (method === "POST" && url.pathname === "/api/night-hours") {
        if (api.nightHoursRefusal) return refused(api.nightHoursRefusal);
        const { on, from = "22:00", to = "07:00" } = body as NightHoursEdit;
        const nightHours = on ? { from, to } : undefined;
        api.remoteAccess = { ...api.remoteAccess, nightHours };
        return json(200, { nightHours: nightHours ?? null });
      }
      if (method === "POST" && url.pathname === "/api/display-theme") {
        const { theme } = body as { theme: DisplayTheme };
        api.remoteAccess = { ...api.remoteAccess, displayTheme: theme };
        return json(200, { displayTheme: theme });
      }
      if (method === "POST" && url.pathname === "/api/remote-access") return proposeRemote(api, body as RemoteSettings);
      if (method === "GET" && url.pathname === "/api/workers") return json(200, api.workers);
      if (method === "POST" && (url.pathname.startsWith("/api/worker") || url.pathname === "/api/machine"))
        return workerCall(api, url.pathname, body as WorkerReq);
      if (method === "GET" && url.pathname === "/api/cloud") return json(200, api.cloud);
      if (method === "POST" && url.pathname === "/api/cloud/sign-in") {
        api.cloud = { ...api.cloud, signIn: { state: "pending", userCode: "WDJB-MJHT", verificationUri: "https://github.com/login/device" } };
        return json(200, api.cloud);
      }
      if (method === "POST" && url.pathname === "/api/cloud/sign-out") {
        const level = { Relay: "", "LAN and Relay": "LAN" }[api.remoteAccess.settings.level];
        if (level !== undefined) {
          api.remoteAccess = { ...api.remoteAccess, settings: { ...api.remoteAccess.settings, level }, relay: { state: "" }, relayQr: undefined };
        }
        api.cloud = { signedIn: false, accountPage: api.cloud.accountPage };
        return json(200, api.cloud);
      }
      if (method === "POST" && url.pathname === "/api/labels") return createLabel(api, body as { repo: string; name: string });
      return json(404, { error: "404 page not found" });
    }),
  );
  return api;
}

interface ItemRequest {
  repo: string;
  account?: string;
  worker?: string;
  anyway?: boolean;
  kind?: "issues";
  number?: number;
  numbers?: number[];
}

// matches says whether a request names this queue item.
function matches(req: ItemRequest, it: QueueItem): boolean {
  const want = req.kind === "issues" ? (req.numbers ?? []) : [req.number];
  return (req.kind ?? "spec") === it.kind && JSON.stringify(numbers(it)) === JSON.stringify(want);
}

// start: the item leaves its repo's queue and a working job appears; or the test's refusal, which lists its job.
function start(api: FakeApi, req: ItemRequest): Response {
  if (api.startRefusal) {
    const { status, job, ...said } = api.startRefusal;
    if (job) api.state = { ...api.state, jobs: [...api.state.jobs, job] };
    return json(status, job ? { ...said, job } : said);
  }
  const repo = api.state.repos.find((r) => r.name === req.repo);
  const item = repo?.queue.find((it) => matches(req, it));
  const kind = item?.kind ?? req.kind ?? "spec";
  const ns = item ? numbers(item) : (req.numbers ?? [req.number ?? 0]);
  const name = `${req.repo.split("/")[1]}-${kind}-${ns[0]}`;
  const job = jobOf({
    id: `job-${ns[0]}`,
    repo: req.repo,
    kind,
    numbers: ns,
    name,
    account: req.account ?? repo?.account ?? "",
    ...(req.worker ? { worker: req.worker } : {}),
    worktree: `/repos/${name}`,
    branch: `code-factory/${name}`,
  });
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) => ({ ...r, queue: r.queue.filter((it) => it !== item) })),
    jobs: [...api.state.jobs, job],
  };
  return json(200, { job });
}

// skip moves a queued item to the repo's skipped list, as the server's state file keeps it.
function skip(api: FakeApi, req: ItemRequest): Response {
  const repo = api.state.repos.find((r) => r.name === req.repo);
  const item = repo?.queue.find((it) => matches(req, it));
  if (!repo || !item) return json(200, {});
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) =>
      r === repo ? { ...r, queue: r.queue.filter((it) => it !== item), skipped: [...r.skipped, item] } : r,
    ),
  };
  return json(200, { skipped: item });
}

// unskip puts a skipped item back at the end of its repo's queue.
function unskip(api: FakeApi, req: ItemRequest): Response {
  const repo = api.state.repos.find((r) => r.name === req.repo);
  const item = repo?.skipped.find((it) => matches(req, it));
  if (!repo || !item) return json(200, {});
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) =>
      r === repo ? { ...r, queue: [...r.queue, item], skipped: r.skipped.filter((it) => it !== item) } : r,
    ),
  };
  return json(200, {});
}

// stop: the job becomes stopped and its spec goes back in its repo's queue.
function stop(api: FakeApi, req: { id: string }): Response {
  if (api.stopRefusal) return refused(api.stopRefusal);
  const job = api.state.jobs.find((j) => j.id === req.id);
  if (!job) return json(200, {});
  const stopped: Job = { ...job, status: "stopped", live: false };
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) =>
      r.name === job.repo
        ? { ...r, queue: [...r.queue, ...requeued(job)] }
        : r,
    ),
    jobs: api.state.jobs.map((j) => (j === job ? stopped : j)),
  };
  return json(200, { job: stopped });
}

// resume: the job is working again, and what it was for leaves its repo's queue.
function resume(api: FakeApi, req: { id: string }): Response {
  if (api.resumeRefusal) return refused(api.resumeRefusal);
  const job = api.state.jobs.find((j) => j.id === req.id);
  if (!job) return json(200, {});
  const { error: _error, ...rest } = job;
  const resumed: Job = { ...rest, status: "working", live: true, failed: false, canResume: false };
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) =>
      r.name === job.repo ? { ...r, queue: r.queue.filter((it) => it.kind !== job.kind || JSON.stringify(numbers(it)) !== JSON.stringify(job.numbers)) } : r,
    ),
    jobs: api.state.jobs.map((j) => (j === job ? resumed : j)),
  };
  return json(200, { job: resumed });
}

// dismiss: the job leaves the jobs list.
function dismiss(api: FakeApi, req: { id: string }): Response {
  if (api.dismissRefusal) return refused(api.dismissRefusal);
  const job = api.state.jobs.find((j) => j.id === req.id);
  api.state = { ...api.state, jobs: api.state.jobs.filter((j) => j !== job) };
  return json(200, { job });
}

// clearFinished dismisses every finished job, as the server does.
function clearFinished(api: FakeApi): Response {
  const dismissed = api.state.jobs.filter((j) => !j.live).map((j) => j.id);
  api.state = { ...api.state, jobs: api.state.jobs.filter((j) => j.live) };
  return json(200, { dismissed });
}

// requeued is what a stopped job puts back in its repo's queue: its spec, or its issue group.
function requeued(job: Job): QueueItem[] {
  if (job.kind === "issues") {
    return [{ kind: "issues", issues: job.numbers.map((n) => ({ number: n, title: `Issue #${n}` })) }];
  }
  return job.numbers.map((n) => ({ kind: "spec" as const, number: n, title: `Spec #${n}` }));
}

// auto switches a repo's Auto as the server does: turning it on lifts a pause for failed jobs.
function auto(api: FakeApi, req: { repo: string; on: boolean }): Response {
  const repo = api.state.repos.find((r) => r.name === req.repo);
  if (!repo) return json(200, { repo: req.repo, auto: req.on });
  const pauses = req.on ? repo.pauses.filter((p) => p.kind !== "failed-jobs") : repo.pauses;
  api.state = { ...api.state, repos: api.state.repos.map((r) => (r === repo ? { ...r, auto: req.on, pauses } : r)) };
  return json(200, { repo: req.repo, auto: req.on });
}

// pause turns the global Pause on or off.
function pause(api: FakeApi, req: { on: boolean }): Response {
  api.state = { ...api.state, paused: req.on };
  return json(200, { paused: req.on });
}

// merge: the job whose pull request waits for the click is merging, and out of Needs you. A review terminal's session is
// at work.
function merge(api: FakeApi, req: { id: string; terminal?: string }): Response {
  if (api.mergeRefusal) return refused(api.mergeRefusal);
  if (req.terminal) {
    const terminals = api.state.terminals.map((t) => (t.id === req.terminal ? { ...t, canMerge: undefined } : t));
    api.state = { ...api.state, terminals };
    return json(200, { terminal: terminals.find((t) => t.id === req.terminal) });
  }
  const job = api.state.jobs.find((j) => j.id === req.id);
  if (!job) return json(200, {});
  const merging: Job = {
    ...job,
    status: "merging",
    failed: false,
    waitsOnYou: false,
    canMerge: false,
    canResume: false,
    error: undefined,
    waiting: undefined,
  };
  api.state = {
    ...api.state,
    jobs: api.state.jobs.map((j) => (j === job ? merging : j)),
    needsYou: api.state.needsYou.filter((n) => n.job !== job.id),
  };
  return json(200, { job: merging });
}

// closeBuilt and End job: the job with nothing to build is stopped, with a note, and out of Needs you.
function closeBuilt(api: FakeApi, req: { id: string; numbers: number[] }): Response {
  if (api.closeBuiltRefusal) return refused(api.closeBuiltRefusal);
  return endNothing(api, req, req.numbers);
}

function endNothing(api: FakeApi, req: { id: string }, closed: number[]): Response {
  const job = api.state.jobs.find((j) => j.id === req.id);
  if (!job) return json(200, {});
  const said = closed.length > 0 ? `closed ${closed.map((n) => `#${n}`).join(" ")}` : "nothing to build";
  const ended: Job = {
    ...job,
    status: "stopped",
    live: false,
    waitsOnYou: false,
    nothingToBuild: undefined,
    built: undefined,
    error: undefined,
    waiting: undefined,
    note: `${said}: ${job.waiting}`,
  };
  api.state = {
    ...api.state,
    jobs: api.state.jobs.map((j) => (j === job ? ended : j)),
    needsYou: api.state.needsYou.filter((n) => n.job !== job.id),
  };
  return json(200, { job: ended });
}

// editRepo changes a repo's config; ownClone takes its folder away.
function editRepo(api: FakeApi, req: RepoEdit & { name: string }): Response {
  if (api.repoRefusal) return refused(api.repoRefusal);
  const kinds = req.autoRunsOn;
  if (kinds) api.workers = { ...api.workers, repos: api.workers.repos.map((r) => (r.name === req.name ? { ...r, autoRunsOn: kinds } : r)) };
  const repo = api.state.repos.find((r) => r.name === req.name);
  if (!repo) return json(200, {});
  const { name: _name, ownClone, ...edit } = req;
  const changed: RepoState = { ...repo, ...edit, ...(ownClone ? { folder: "" } : {}) };
  api.state = { ...api.state, repos: api.state.repos.map((r) => (r === repo ? changed : r)) };
  return json(200, { repo: changed });
}

// byName lists repos as the server's state does: by owner/name with letter case ignored, two names differing only
// in case by their code units. A repo added, or the repos a reload reads, come back in this order; the repos a test
// gives installFakeApi are taken as the server answered them.
function byName(repos: RepoState[]): RepoState[] {
  const cmp = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
  return [...repos].sort((a, b) => cmp(a.name.toLowerCase(), b.name.toLowerCase()) || cmp(a.name, b.name));
}

// addRepo adds a repo by the name typed, or by the owner/name at the end of a link, with no folder; or from a folder,
// with acme/<the folder's last part> standing in for the checkout's GitHub remote.
function addRepo(api: FakeApi, req: RepoAdd): Response {
  if (api.addRepoRefusal) return refused(api.addRepoRefusal);
  const last = (path: string, n: number) => path.split("/").filter(Boolean).slice(-n).join("/");
  const name = req.name ? last(req.name, 2) : `acme/${last(req.folder ?? "", 1)}`;
  const repo = repoOf(name, {
    folder: req.folder ?? "",
    account: req.account,
    sessionsAtOnce: req.sessionsAtOnce || 1,
    issuesPerGroup: req.issuesPerGroup || 5,
    onlyAssignedToMe: req.onlyAssignedToMe,
  });
  api.state = { ...api.state, repos: byName([...api.state.repos, repo]) };
  return json(200, { repo });
}

// finishSetup writes the first config, the accounts and the repo in one save: they are added and the config is
// loaded.
function finishSetup(api: FakeApi, req: Setup): Response {
  if (api.setupRefusal) return refused(api.setupRefusal);
  for (const a of req.accounts ?? []) addAccount(api, a);
  const r = addRepo(api, req.repo);
  api.state = { ...api.state, config: { status: "loaded" } };
  if (req.openAtLogin !== undefined && api.state.openAtLogin && api.openAtLoginError) {
    return json(200, { openAtLoginError: api.openAtLoginError });
  }
  return r;
}

// reloadConfig reads the config file again: the status (and, once loaded, the repos) become what the file holds
// (reloadsTo), and it answers with the status.
function reloadConfig(api: FakeApi): Response {
  const file = api.reloadsTo ?? { config: api.state.config! };
  api.state = { ...api.state, config: file.config, repos: file.config.status === "loaded" ? byName(file.repos ?? []) : [] };
  return json(200, file.config);
}

// removeRepo takes a repo out of the config: it leaves the state, its jobs stay.
function removeRepo(api: FakeApi, req: { name: string }): Response {
  if (api.removeRefusal) return refused(api.removeRefusal);
  api.state = { ...api.state, repos: api.state.repos.filter((r) => r.name !== req.name) };
  return json(200, { removed: req.name });
}

// createLabel creates a repo's missing label: its warning clears.
function createLabel(api: FakeApi, req: { repo: string; name: string }): Response {
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) => (r.name === req.repo ? { ...r, missingLabels: r.missingLabels.filter((l) => l.name !== req.name) } : r)),
  };
  return json(200, { repo: req.repo, created: req.name });
}

// guide is the getting-started guide's checklist as the server reports it: the default account first, then the
// named ones; each repo with its folder (its own clone's place when the config has none), its setup and its missing labels.
function guide(api: FakeApi): Guide {
  const named = api.state.accounts.filter((a) => a.name !== "");
  return {
    accounts: [{ name: "", installed: api.guide.installed[""] ?? false }].concat(
      named.map((a) => ({ name: a.name, configDir: a.configDir, installed: api.guide.installed[a.name] ?? false })),
    ),
    repos: api.state.repos.map((r) => ({
      name: r.name,
      folder: r.folder || r.cloneFolder,
      ownClone: r.folder ? undefined : true,
      setUp: api.guide.setUp[r.name] ?? false,
      missingLabels: r.missingLabels,
    })),
  };
}

// chooseFolder answers as the server's folder picker does, once folderPickOpen (if any) resolves.
async function chooseFolder(api: FakeApi): Promise<Response> {
  if (api.folderPickOpen) await api.folderPickOpen;
  const pick = api.folderPick ?? { status: 500, error: "the folder picker failed: no folderPick in the fake" };
  if ("status" in pick) return json(pick.status, { error: pick.error });
  return json(200, pick);
}

// openTerminal opens a blank terminal as the server does: listed in the state's terminals, apart from the jobs. With
// an issue it is that issue's triage terminal, or with explain its explain terminal: the one open already, of either
// kind, if any, and its rows name it;
// with a pull request, that pull request's review terminal in the same way.
function openTerminal(api: FakeApi, req: { repo: string; kind: BlankTerminal["kind"]; issue?: number; explain?: "human" | "waiting"; pullRequest?: number; worker?: string }): Response {
  if (api.terminalRefusal) return refused(api.terminalRefusal);
  const terminals = api.state.terminals;
  const open = terminals.find((t) => t.repo === req.repo && ((req.issue && t.issue === req.issue) || (req.pullRequest && t.pullRequest === req.pullRequest)));
  if (open) return json(200, { terminal: open });
  const id = `t${terminals.length + 100}`;
  const terminal = terminalOf({ id, repo: req.repo, kind: req.kind, ...(req.issue && { issue: req.issue }), ...(req.explain && { name: `${req.repo.split("/")[1]}-explain-${req.issue}` }), ...(req.pullRequest && { pullRequest: req.pullRequest }), ...(req.worker && { worker: req.worker }) });
  api.state = { ...api.state, terminals: [...terminals, terminal] };
  setRowTerminal(api, terminal, id);
  return json(200, { terminal });
}

// setRowTerminal names a triage, explain or review terminal on its issue's or pull request's rows (id undefined: none open), as the
// server's state does.
function setRowTerminal(api: FakeApi, t: BlankTerminal, id: string | undefined) {
  const named = <R extends { number: number; terminal?: string }>(rows: R[], n?: number) => rows.map((r) => (r.number === n ? { ...r, terminal: id } : r));
  api.state = {
    ...api.state,
    repos: api.state.repos.map((r) => (r.name === t.repo ? { ...r, triage: named(r.triage, t.issue), human: named(r.human, t.issue), waiting: named(r.waiting, t.issue), pullRequests: named(r.pullRequests, t.pullRequest) } : r)),
  };
}

// closeTerminal kills a blank terminal as the server does: it leaves the list.
function closeTerminal(api: FakeApi, req: { id: string }): Response {
  const terminals = api.state.terminals;
  const t = terminals.find((t) => t.id === req.id);
  if (t) setRowTerminal(api, t, undefined);
  api.state = { ...api.state, terminals: terminals.filter((t) => t.id !== req.id) };
  return json(200, { closed: req.id });
}

// addAccount adds a named account; it shows not yet checked.
function addAccount(api: FakeApi, req: { name: string; configDir: string }): Response {
  if (api.addAccountRefusal) return refused(api.addAccountRefusal);
  const account = accountOf({ name: req.name, configDir: req.configDir, checked: false, loggedIn: false });
  api.state = { ...api.state, accounts: [...api.state.accounts, account] };
  return json(200, { account: { name: req.name, configDir: req.configDir } });
}

// editAccount renames a named account, changes its config folder, or sets its usage cap.
function editAccount(api: FakeApi, req: AccountEdit & { name: string }): Response {
  if (api.accountRefusal) return refused(api.accountRefusal);
  const account = api.state.accounts.find((a) => a.name === req.name);
  if (!account) return json(200, {});
  const newName = req.newName || req.name;
  const changed: Account = { ...account, name: newName, configDir: req.configDir || account.configDir, usageCap: req.usageCap ?? account.usageCap };
  if (req.newName || req.configDir) changed.checked = false;
  api.state = { ...api.state, accounts: api.state.accounts.map((a) => (a === account ? changed : a)) };
  return json(200, { account: { name: changed.name, configDir: changed.configDir } });
}

// removeAccount takes a named account out.
function removeAccount(api: FakeApi, req: { name: string }): Response {
  if (api.removeAccountRefusal) return refused(api.removeAccountRefusal);
  api.state = { ...api.state, accounts: api.state.accounts.filter((a) => a.name !== req.name) };
  return json(200, {});
}

// loginFolder is the folder the server keys a login on: ~/.claude is the default account's, "".
function loginFolder(dir: string): string {
  const d = dir.trim().replace(/(.)\/+$/, "$1");
  return d === "~/.claude" ? "" : d;
}

interface LoginRequest {
  configDir: string;
  worker?: string;
}

// loginKey is what api.logins keys a login on: the folder here, or the worker and the folder there.
export function loginKey(worker: string, dir: string): string {
  return worker ? `${worker}:${dir}` : dir;
}

function blankLogin(dir: string, worker: string): LoginState {
  return worker ? { worker, configDir: dir, phase: "" } : { configDir: dir, phase: "" };
}

function loginOf(api: FakeApi, dir: string, worker = ""): LoginState {
  return api.logins[loginKey(worker, loginFolder(dir))] ?? blankLogin(loginFolder(dir), worker);
}

// readLogin is GET /api/login: a checking login finishes once loginChecks is off.
function readLogin(api: FakeApi, dir: string, worker = ""): LoginState {
  const cur = loginOf(api, dir, worker);
  if (cur.phase === "checking" && !api.loginChecks) signedIn(api, cur.configDir, worker);
  return loginOf(api, dir, worker);
}

// signedIn ends the login for dir signed in: the account with that folder shows signed in, on pro; on a worker, its
// readiness checked again: the account signed in there, and Ready once nothing else is missing.
function signedIn(api: FakeApi, dir: string, worker = "") {
  api.logins = { ...api.logins, [loginKey(worker, dir)]: { ...loginOf(api, dir, worker), phase: "done" } };
  if (worker) {
    api.workers = {
      ...api.workers,
      workers: api.workers.workers.map((w) => {
        if (w.alias !== worker || !w.readiness) return w;
        const shown = dir === "" ? "~/.claude" : dir;
        const account = w.readiness.accounts?.find((a) => a.dir === shown)?.name;
        // An account signed in there is usable, so one still signed out holds back only its own repos.
        const problems = (w.readiness.problems ?? [])
          .filter((p) => !(["sign-in", "other-login"].includes(p.kind) && (p.account ?? "") === account))
          .map((p) => (p.kind === "sign-in" ? { ...p, blocks: false } : p));
        const accounts = (w.readiness.accounts ?? []).map((a) => (a.dir === shown ? { ...a, signedIn: true, signIn: undefined } : a));
        return { ...w, readiness: { ...w.readiness, problems, accounts, status: problems.some((p) => p.blocks) ? "not-ready" : "ready" } };
      }),
    };
    return;
  }
  api.state = {
    ...api.state,
    accounts: api.state.accounts.map((a) =>
      (a.configDir ?? "") === dir ? { ...a, checked: true, loggedIn: true, plan: "pro", loginEnded: undefined, signIn: undefined } : a,
    ),
  };
  if (dir === "" && api.defaultAccount) api.defaultAccount = { ...api.defaultAccount, loggedIn: true, plan: "pro" };
}

function startGitHubSignIn(api: FakeApi, { alias }: { alias: string }): Response {
  const cur = api.githubSignIns[alias];
  const login: LoginState =
    cur && running(cur) ? cur : { worker: alias, configDir: "", phase: "waiting", url: "https://github.com/login/device", code: FAKE_GITHUB_CODE };
  api.githubSignIns = { ...api.githubSignIns, [alias]: login };
  return json(200, { login });
}

// startGitHubTokenSignIn signs in with a token: done once read again with githubApproves set, refused with githubRefuses.
function startGitHubTokenSignIn(api: FakeApi, { alias }: { alias: string }): Response {
  const login: LoginState = api.githubRefuses
    ? { worker: alias, configDir: "", phase: "failed", token: true, error: api.githubRefuses }
    : { worker: alias, configDir: "", phase: "starting", token: true };
  api.githubSignIns = { ...api.githubSignIns, [alias]: login };
  return json(200, { login });
}

function gitHubSignIn(api: FakeApi, alias: string): Response {
  const cur = api.githubSignIns[alias] ?? { worker: alias, configDir: "", phase: "" };
  if (!running(cur) || !api.githubApproves) return json(200, { login: cur });
  const login: LoginState = { worker: alias, configDir: "", phase: "done", url: cur.url };
  api.githubSignIns = { ...api.githubSignIns, [alias]: login };
  api.workers = {
    ...api.workers,
    workers: api.workers.workers.map((w) => {
      if (w.alias !== alias || !w.readiness) return w;
      const problems = (w.readiness.problems ?? []).filter((p) => p.kind !== "github-sign-in" && p.kind !== "github-push");
      return {
        ...w,
        readiness: { ...w.readiness, problems, githubLogin: api.githubApproves, status: problems.some((p) => p.blocks) ? "not-ready" : "ready" },
      };
    }),
  };
  return json(200, { login });
}

function cancelGitHubSignIn(api: FakeApi, { alias }: { alias: string }): Response {
  const login: LoginState = { worker: alias, configDir: "", phase: "failed", error: "the sign-in was canceled" };
  api.githubSignIns = { ...api.githubSignIns, [alias]: login };
  return json(200, { login });
}

function startInstall(api: FakeApi, { alias, plan, docker }: { alias: string; plan: string; docker?: boolean }): Response {
  const step = api.workers.workers.find((w) => w.alias === alias)?.setup.find((s) => s.step === "tools");
  const now = docker ? step?.dockerPlan : step?.plan;
  if (now?.id !== plan) return json(409, { error: "what this machine needs has changed since these commands were shown, so nothing was run: look at them again" });
  const runs = now.commands.filter((c) => !c.byOperator).map((c, i) => ({ tools: c.tools, command: c.command ?? "", state: i === 0 ? ("running" as const) : ("waiting" as const) }));
  const install: Install = { plan, phase: "running", runs };
  api.installs = { ...api.installs, [alias]: install };
  return json(200, { install });
}

function cancelInstall(api: FakeApi, { alias }: { alias: string }): Response {
  const cur = api.installs[alias] ?? { phase: "", runs: [] };
  const install: Install = {
    ...cur,
    phase: "failed",
    error: "the install was canceled",
    runs: cur.runs.map((r) => (r.state === "running" ? { ...r, state: "failed" } : r)),
  };
  api.installs = { ...api.installs, [alias]: install };
  return json(200, { install });
}

// folderSignedIn is GET /api/login/check: claude is signed in to the folder already, or a login here signed it in.
function folderSignedIn(api: FakeApi, dir: string): boolean {
  const d = loginFolder(dir);
  return (api.signedInFolders ?? []).some((f) => loginFolder(f) === d) || api.logins[d]?.phase === "done";
}

function running(l: LoginState): boolean {
  return l.phase === "starting" || l.phase === "waiting";
}

function startLogin(api: FakeApi, req: LoginRequest): Response {
  const dir = loginFolder(req.configDir);
  const worker = req.worker ?? "";
  const key = loginKey(worker, dir);
  const cur = api.logins[key];
  if (cur && running(cur)) return json(200, { login: cur });
  api.loginRuns++;
  const login: LoginState = api.loginRefusal
    ? { ...blankLogin(dir, worker), phase: "failed", error: api.loginRefusal }
    : { ...blankLogin(dir, worker), phase: "waiting", url: FAKE_LOGIN_URL };
  api.logins = { ...api.logins, [key]: login };
  return json(200, { login });
}

// loginCode signs the login in, as claude does with a good code: the account with that folder shows signed in.
function loginCode(api: FakeApi, req: LoginRequest & { code: string }): Response {
  const dir = loginFolder(req.configDir);
  const worker = req.worker ?? "";
  const key = loginKey(worker, dir);
  const cur = api.logins[key] ?? blankLogin(dir, worker);
  const login: LoginState =
    req.code === "bad#code"
      ? { ...blankLogin(dir, worker), phase: "failed", url: cur.url, error: "claude auth login failed (exit status 1): Login failed: Invalid code" }
      : { ...blankLogin(dir, worker), phase: "checking", url: cur.url };
  api.logins = { ...api.logins, [key]: login };
  if (login.phase === "checking" && !api.loginChecks) signedIn(api, dir, worker);
  return json(200, { login: cur });
}

function cancelLogin(api: FakeApi, req: LoginRequest): Response {
  const dir = loginFolder(req.configDir);
  const worker = req.worker ?? "";
  const key = loginKey(worker, dir);
  const cur = api.logins[key];
  if (!cur) return json(200, { login: blankLogin(dir, worker) });
  const login: LoginState = running(cur) ? { ...cur, phase: "failed", error: "the sign-in was canceled" } : cur;
  api.logins = { ...api.logins, [key]: login };
  return json(200, { login });
}

// A level's [LAN, Internet, Relay]: a change narrows when it turns none of them on.
const levelRank: Record<string, [number, number, number]> = {
  "": [0, 0, 0],
  LAN: [1, 0, 0],
  Internet: [0, 1, 0],
  "LAN and Internet": [1, 1, 0],
  Relay: [0, 0, 1],
  "LAN and Relay": [1, 0, 1],
};

// proposeRemote is POST /api/remote-access: a narrowing change applied, any other kept as the pending change.
function proposeRemote(api: FakeApi, req: RemoteSettings): Response {
  if (api.remoteRefusal) return refused(api.remoteRefusal);
  const cur = api.remoteAccess.settings;
  const port = req.port || 443;
  const to = { ...req, port, listenPort: req.listenPort === port ? 0 : req.listenPort };
  const [cl, ci, cr] = levelRank[cur.level]!;
  const [nl, ni, nr] = levelRank[to.level]!;
  const narrows = cur.hostname === to.hostname && cur.port === to.port && (cur.listenPort || cur.port) === (to.listenPort || to.port) && cur.certFile === to.certFile && cur.keyFile === to.keyFile &&
    cur.trustForwardedFor === to.trustForwardedFor && nl <= cl && ni <= ci && nr <= cr && (!to.allowTerminal || cur.allowTerminal);
  if (narrows) {
    api.remoteAccess = { ...api.remoteAccess, settings: to, ownCert: to.certFile !== "" };
    return json(200, { applied: true });
  }
  const pending = { id: `c${api.calls.length}`, from: cur, to };
  api.remoteAccess = { ...api.remoteAccess, pending };
  return json(200, { applied: false, pending });
}

// FAKE_HOST_KEY is the host key every machine added by its address shows.
export const FAKE_HOST_KEY = {
  outcome: "confirm",
  hostKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ3KhXdTwQp0kCRZrWXHwH9sBLhGRYhUfBCtbdNTPR4P",
  keyType: "ED25519",
  fingerprint: "SHA256:C3GNc+9pVzFjQjBokKIJ4mmI0IUDXh0f/bZpspj5V5k",
} satisfies WorkerConnect;

type WorkerReq = { name?: string; hostKey?: string; alias?: string; sessionsAtOnce?: number; implementersAtOnce?: number };

// settingUp is what an added worker has until its setup is finished. The server decides its steps: a test that needs them
// changes api.workers.
const settingUp = (r: Readiness) => ({ settingUp: true, setup: [], ...(r.status === "ready" && { canFinish: true }) });

// SUGGESTED are the numbers the server suggests for every machine here: it works them out from its CPUs and memory, and
// gives them to a worker added with none.
const SUGGESTED = { sessionsAtOnce: 2, implementersAtOnce: 3 };

interface CapacityReq {
  alias: string;
}

// capacityCall is a worker's or the Mac's capacity test: started it runs, canceled it is done, and dismissed it is forgotten.
function capacityCall(api: FakeApi, method: string, url: URL, req: CapacityReq): Response {
  const alias = (method === "GET" ? url.searchParams.get("alias") : req.alias) ?? "";
  const set = (test: CapacityTest) => {
    api.capacity = { ...api.capacity, [alias]: test };
  };
  switch (url.pathname.replace("/api/machine/", "/api/worker/")) {
    case "/api/worker/capacity":
      if (method === "GET") break;
      if (api.workerRefusal) return refused(api.workerRefusal);
      set({ phase: "running", rounds: [] });
      break;
    case "/api/worker/capacity/cancel":
      set({ ...(api.capacity[alias] ?? { rounds: [] }), phase: "done", stopped: "canceled" });
      break;
    case "/api/worker/capacity/dismiss":
      set({ phase: "", rounds: [] });
  }
  return json(200, { test: api.capacity[alias] ?? { phase: "", rounds: [] } });
}

interface DisplayReq {
  alias: string;
  plan: string;
  choice: "set-up" | "remove";
}

// REMOVE_DISPLAY is the plan that removes a wall display, the same on every worker.
export const REMOVE_DISPLAY: InstallPlan = { id: "remove", commands: [{ tools: ["Close its browser"], command: "kill it" }, { tools: ["Remove its files"], command: "rm -rf ~/.code-factory/wall-display" }] };

// displayCall is a worker's wall display: started it runs, and canceled it has failed.
function displayCall(api: FakeApi, method: string, url: URL, req: DisplayReq): Response {
  const alias = method === "GET" ? (url.searchParams.get("alias") ?? "") : req.alias;
  if (api.workerRefusal) return refused(api.workerRefusal);
  switch (url.pathname) {
    case "/api/worker/display/check":
      return json(200, { check: api.displayChecks[alias] ?? { missing: [], warnings: [] } });
    case "/api/worker/display/state":
      return json(200, { state: api.displayStates[alias] ?? { browser: "closed" } });
    case "/api/worker/display/cancel":
      api.displayRuns = { ...api.displayRuns, [alias]: { ...api.displayRuns[alias]!, phase: "failed", error: "the change to the wall display was canceled" } };
      break;
    case "/api/worker/display": {
      if (method === "GET") break;
      const plan = req.choice === "remove" ? REMOVE_DISPLAY : api.displayChecks[alias]!.plan!;
      api.displayRuns = {
        ...api.displayRuns,
        [alias]: { plan: req.plan, choice: req.choice, phase: "running", runs: plan.commands.map((c, i) => ({ tools: c.tools, command: c.command ?? "", state: i ? "waiting" : "running" })) },
      };
      return json(200, { install: api.displayRuns[alias] });
    }
  }
  return json(200, { install: api.displayRuns[alias] ?? { phase: "", runs: [] }, remove: REMOVE_DISPLAY });
}

// workerCall is a Workers POST: implementers at once 0 is 5, and left out is kept on a change. A check is never
// refused; the others answer workerRefusal when the test gives one.
function workerCall(api: FakeApi, path: string, req: WorkerReq): Response {
  const w = api.workers;
  if (api.workerRefusal && path !== "/api/worker/check") return refused(api.workerRefusal);
  const alias = req.alias ?? "";
  const check = (): Readiness =>
    api.readiness[alias] ?? { status: "unreachable", error: `ssh ${alias}: Connection refused`, checked: "2026-12-18T12:00:00Z" };
  const has = w.workers.some((x) => x.alias === alias);
  const impl = req.implementersAtOnce;
  switch (path) {
    case "/api/machine":
      api.workers = { ...w, machineSessionsAtOnce: req.sessionsAtOnce ?? w.machineSessionsAtOnce, machineImplementersAtOnce: impl ? impl : impl === 0 ? 5 : w.machineImplementersAtOnce };
      return json(200, req);
    case "/api/worker/check": {
      const r = check();
      if (has) api.workers = { ...w, workers: w.workers.map((x) => (x.alias === alias ? { ...x, readiness: r } : x)) };
      return json(200, r);
    }
    case "/api/workers": {
      const r = check();
      api.workers = { ...w, workers: [...w.workers, { alias, ...SUGGESTED, readiness: r, jobs: [], ...settingUp(r) }] };
      return json(200, r);
    }
    case "/api/worker/connect": {
      const name = req.name ?? "";
      if (w.aliases.includes(name)) return json(200, { outcome: "alias", text: `${name} is already a Host in your ~/.ssh/config.` } satisfies WorkerConnect);
      if (!req.hostKey) return json(200, FAKE_HOST_KEY);
      if (api.connects) return json(200, api.connects);
      const r = api.readiness[name] ?? { status: "ready", checked: "2026-12-18T12:00:00Z" };
      api.workers = { ...w, workers: [...w.workers, { alias: name, ...SUGGESTED, readiness: r, jobs: [], ...settingUp(r) }] };
      return json(200, { outcome: "connected", check: r } satisfies WorkerConnect);
    }
    case "/api/worker":
      api.workers = { ...w, workers: w.workers.map((x) => (x.alias === alias ? { ...x, sessionsAtOnce: req.sessionsAtOnce ?? x.sessionsAtOnce, implementersAtOnce: impl === undefined ? x.implementersAtOnce : impl || 5, afterJobs: undefined } : x)) };
      return json(200, req);
    case "/api/worker/suggestion/dismiss":
      api.workers = { ...w, workers: w.workers.map((x) => (x.alias === alias ? { ...x, afterJobs: undefined } : x)) };
      return json(200, { dismissed: alias });
    case "/api/workers/cloud": {
      const name = (req as { name?: string }).name ?? "";
      const added = { alias: name, sessionsAtOnce: 1, implementersAtOnce: 1, jobs: [], cloud: true, state: "creating" as const, settingUp: true, setup: [] };
      api.workers = { ...w, workers: [...w.workers, added] };
      return json(200, added);
    }
    case "/api/worker/finish":
      api.workers = { ...w, workers: w.workers.map((x) => (x.alias === alias ? { ...x, settingUp: undefined, canFinish: undefined } : x)) };
      return json(200, { finished: alias });
    case "/api/worker/remove":
      api.workers = { ...w, workers: w.workers.filter((y) => y.alias !== alias) };
      return json(200, { removed: alias });
  }
  return json(404, { error: "404 page not found" });
}

// refresh is the refresh icon's pass: each repo's queue as GitHub holds it now (onGitHub), read just now.
function refresh(api: FakeApi): Response {
  if (api.refreshRefusal) return refused(api.refreshRefusal);
  const onGitHub = api.onGitHub ?? {};
  const queuesReadAt = new Date().toISOString().replace(/\.\d+Z$/, "Z");
  api.state = {
    ...api.state,
    queuesReadAt,
    repos: api.state.repos.map((r) => ({ ...r, queue: onGitHub[r.name] ?? r.queue })),
  };
  return json(200, { queuesReadAt });
}
