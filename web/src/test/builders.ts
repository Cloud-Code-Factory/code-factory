import type { Account, BlankTerminal, Job, Passkey, Problem, RemoteStatus, RepoState, State, Worker, WorkerMachine, Workers } from "../api";

// Builders for the API types the console's tests build most. Each fills in what a test doesn't care about and takes
// the fields it does as overrides, so a test names only what matters to it.

const ENDED = ["failed", "stopped", "merged"];

// job is a job in acme/widgets, working unless status says otherwise. What follows from its id and status does unless
// overridden: its number is the id's digits (1 without), its name the repo's short name, kind and number, its title that name, it is live
// until it failed, stopped or merged, failed when it failed, and it waits on you when it has a waiting.
export function job(more: Partial<Job> = {}): Job {
  const id = more.id ?? "j1";
  const repo = more.repo ?? "acme/widgets";
  const kind = more.kind ?? "spec";
  const numbers = more.numbers ?? [Number(id.replace(/\D/g, "")) || 1];
  const status = more.status ?? "working";
  const name = more.name ?? `${repo.split("/")[1]}-${kind}-${numbers[0]}`;
  return {
    id,
    repo,
    kind,
    numbers,
    name,
    title: name,
    account: "",
    status,
    failed: status === "failed",
    live: !ENDED.includes(status),
    waitsOnYou: more.waiting !== undefined,
    canMerge: false,
    canResume: false,
    started: "2026-12-17T12:00:00Z",
    ...more,
  };
}

// repo is a repo with an empty queue, on the default account, its checkout under /code, with the default labels and
// settings, Auto off, Merge on Ask, and nothing held, skipped, missing, in triage, for a human, waiting, open as a pull request or placed.
export function repo(name: string, more: Partial<RepoState> = {}): RepoState {
  return {
    name,
    account: "",
    folder: `/code/${name.split("/")[1]}`,
    cloneFolder: `/Users/me/code-factory/${name}`,
    sessionsAtOnce: 1,
    issuesPerGroup: 5,
    onlyAssignedToMe: false,
    labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" },
    skipLabels: [],
    merge: "ask",
    autoRunsOn: ["mac"],
    neverUseWorkers: !(more.autoRunsOn ?? []).some((k) => k !== "mac"), // as a config without it loads
    workerTools: [],
    workerToolInstalls: {},
    model: "",
    queue: [],
    held: [],
    skipped: [],
    queueReading: false,
    missingLabels: [],
    triage: [],
    human: [],
    waiting: [],
    pullRequests: [],
    auto: false,
    slotsHeld: 0,
    pauses: [],
    machines: [],
    ...more,
  };
}

// state is the server's state with a config loaded and the guide seen, no repos, jobs, terminals, windows, waits,
// nothing up next, no accounts, nothing paused, no update, and remote access off.
export function state(more: Partial<State> = {}): State {
  return {
    answeredAt: new Date().toISOString(),
    config: { status: "loaded" },
    repos: [],
    jobs: [],
    terminals: [],
    unknownWindows: [],
    needsYou: [],
    upNext: [],
    paused: false,
    autoHeld: false,
    accounts: [],
    defaultModel: "opus",
    canChooseFolder: false,
    version: "",
    update: { current: "", newer: false, updatable: false, command: "", upgrade: { state: "idle" } },
    remote: remote(),
    guideSeen: true,
    ...more,
  };
}

// account is a signed-in account with no usage and nothing capping Auto: the default account unless named.
export function account(more: Partial<Account> = {}): Account {
  return {
    name: "",
    checked: true,
    loggedIn: true,
    usage: [],
    noCap: true,
    usageCap: 70,
    ...more,
  };
}

// terminal is a blank shell terminal in acme/widgets, on the Mac.
export function terminal(more: Partial<BlankTerminal> = {}): BlankTerminal {
  const id = more.id ?? "t1";
  const repo = more.repo ?? "acme/widgets";
  const kind = more.kind ?? "shell";
  const name = more.name ?? `${repo.split("/")[1]}-${more.issue ? `triage-${more.issue}` : more.pullRequest ? `review-${more.pullRequest}` : `${kind}-${id}`}`;
  return {
    id,
    repo,
    kind,
    name,
    title: name,
    created: "2026-12-17T12:00:00Z",
    ...more,
  };
}

// remote is remote access as this device sees it: off, on this machine's console, with the live terminal, and with Code Factory
// Cloud available.
export function remote(more: Partial<RemoteStatus> = {}): RemoteStatus {
  return { level: "", remote: false, terminal: true, internet: false, push: false, cloudAvailable: true, ...more };
}

// worker is a worker as Settings lists it, named gpu-box unless aliased: one session at once, the default
// implementers, no jobs, and no readiness check finished yet.
export function worker(more: Partial<Worker> = {}): Worker {
  return { alias: "gpu-box", sessionsAtOnce: 1, implementersAtOnce: 5, jobs: [], setup: [], ...more };
}

// problem is a worker's problem that stops its jobs, its text (the CLI's) its kind unless given.
export function problem(kind: Problem["kind"], more: Partial<Problem> = {}): Problem {
  return { kind, blocks: true, text: kind, ...more };
}

// workers is Settings' Workers as the Mac's console has it: a Mac with no jobs, no cap and the default implementers, and no
// workers.
export function workers(more: Partial<Workers> = {}): Workers {
  return {
    canEdit: true,
    machineSessionsAtOnce: 0,
    machineImplementersAtOnce: 5,
    mac: { os: "darwin", arch: "arm64", cpus: 12, jobs: [] },
    workers: [],
    aliases: [],
    repos: [],
    ...more,
  };
}

// workerMachine is a worker's resource use as last sampled, for gpu-box unless named: none read yet.
export function workerMachine(more: Partial<WorkerMachine> = {}): WorkerMachine {
  return { worker: "gpu-box", sampled: "2026-12-17T12:00:00Z", ...more };
}

// passkey is an approved passkey for cf.example.net, the hostname set now, with no device getting push notifications.
export function passkey(more: Partial<Passkey> = {}): Passkey {
  return {
    id: "pk1",
    name: "Safari on iPhone",
    address: "203.0.113.7",
    hostname: "cf.example.net",
    added: "2026-12-17T12:00:00Z",
    approved: true,
    current: true,
    push: [],
    ...more,
  };
}
