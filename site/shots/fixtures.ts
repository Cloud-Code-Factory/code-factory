// Fixture data for the console's screenshots (make site-shots, ADR 0004): made-up repos, issues and accounts, built
// with the console tests' builders (web/src/test/builders.ts) and typed with the console's own API types
// (web/src/api.ts, generated from the Go types; ADR 0011), so a change to the API's shape fails `astro check` in
// make test-site. The fixtures give only the scene's own values: the org, the home folder, the accounts' usage. Nothing
// here is real: the repos are in the made-up acme org, the accounts are alex's, and the token is a placeholder.
import type { Account, Job, NeedsYou, QueueItem, RepoState, State, TreeUse } from "../../web/src/api";
import type { DisplayNext } from "../../web/src/generated/server";
import * as base from "../../web/src/test/builders.ts";

// The builders a scene uses as they are: nothing in them is the scene's own.
export { passkey, problem, remote, terminal, worker, workerMachine, workers } from "../../web/src/test/builders.ts";

// The clock every scene is shot at: the page's times ("12m ago", resets, finishes) are worked out from it.
export const NOW = new Date("2026-03-10T14:30:00Z");

// The token in the link the page is opened with: any 32+ hex digits do, nothing checks it.
export const TOKEN = "0".repeat(64);

// The made-up GitHub org every repo is in, and the made-up home every folder is under.
export const ORG = "acme";
export const HOME = "/Users/alex";

// ago is the time minutes before NOW, as the server writes times.
export function ago(minutes: number): string {
  return new Date(NOW.getTime() - minutes * 60_000).toISOString();
}

// later is the time minutes after NOW.
export function later(minutes: number): string {
  return new Date(NOW.getTime() + minutes * 60_000).toISOString();
}

// spec and issues are queue items.
export function spec(number: number, title: string): QueueItem {
  return { kind: "spec", number, title };
}

export function issues(...list: [number, string][]): QueueItem {
  return { kind: "issues", issues: list.map(([number, title]) => ({ number, title })) };
}

// repo is a repo of the acme org, checked out under alex's home, with the given changes.
export function repo(name: string, more: Partial<RepoState> = {}): RepoState {
  return base.repo(`${ORG}/${name}`, { folder: `${HOME}/code/${name}`, cloneFolder: `${HOME}/code-factory/${ORG}/${name}`, ...more });
}

// account is an account signed in on the Max plan, with usage in both windows.
export function account(name: string, fiveHour: number, sevenDay: number, more: Partial<Account> = {}): Account {
  return base.account({
    name,
    configDir: name === "" ? undefined : `${HOME}/.claude-${name}`,
    plan: "Max",
    loginEndsAt: later(60 * 24 * 20),
    usage: [
      { window: "five_hour", usedPercentage: fiveHour, resetsAt: later(140) },
      { window: "seven_day", usedPercentage: sevenDay, resetsAt: later(60 * 24 * 3) },
    ],
    noCap: false,
    ...more,
  });
}

export const GB = 1024 ** 3;

// use is a made-up process tree's resource use: its CPU in core-percent and its memory in GB.
export function use(cpuPercent: number, memoryGB: number): TreeUse {
  return { cpuPercent, memoryBytes: Math.round(memoryGB * GB) };
}

// job is a job of the repo (its short name, as repo takes it) on numbers, started minutes ago: working by default.
// A live job has resource use, made up from its first number; a job that isn't live has none.
export function job(id: string, repoName: string, kind: Job["kind"], numbers: number[], minutes: number, more: Partial<Job> = {}): Job {
  const name = `${repoName}-${kind}-${numbers[0]}`; // as internal/jobs names it (and the builder): the first number
  const j = base.job({
    id,
    repo: `${ORG}/${repoName}`,
    kind,
    numbers,
    worktree: `${HOME}/code/${repoName}/.claude/worktrees/${name}`,
    branch: `code-factory/${name}`,
    started: ago(minutes),
    since: ago(minutes),
    resources: use(20 + ((numbers[0] * 37) % 110), 0.6 + ((numbers[0] * 13) % 17) / 10),
    ...more,
  });
  if (!j.live) delete j.resources;
  return j;
}

// waiting is the job waiting on you (a permission prompt, say), and its entry in Needs you.
export function waiting(j: Job, why: string, minutes: number, waitKind = "permission_prompt"): { job: Job; needsYou: NeedsYou } {
  const since = ago(minutes);
  return {
    job: { ...j, status: "needs-you", waiting: why, waitKind, since, waitsOnYou: true },
    needsYou: { job: j.id, name: j.name, repo: j.repo, why, since, waitKind },
  };
}

// upNext is the first item of each repo's queue, those with Auto on first, as the server picks them (internal/server's
// upNext): Overview lists them.
function upNext({ repos, paused, autoHeld }: Partial<State> & Pick<State, "repos">): DisplayNext[] {
  const next = repos
    .filter((r) => r.queue.length > 0)
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((r): DisplayNext => {
      const [item] = r.queue;
      const first = item.issues?.[0];
      return {
        repo: r.name,
        numbers: item.issues?.map((i) => i.number) ?? [item.number ?? 0],
        title: first?.title ?? item.title ?? "",
        auto: !r.auto ? "off" : paused || autoHeld || r.pauses?.length ? "paused" : "on",
      };
    });
  return [...next.filter((n) => n.auto !== "off"), ...next.filter((n) => n.auto === "off")];
}

// state is the whole of GET /api/state, loaded and seen before, from what a scene gives.
export function state(s: Partial<State> & Pick<State, "repos">): State {
  return base.state({
    answeredAt: new Date(NOW).toISOString(),
    version: "v1.4.0",
    machine: { cpuPercent: 34, memoryUsedBytes: Math.round(21.4 * GB), memoryTotalBytes: 32 * GB, pressure: "normal" },
    upNext: upNext(s),
    ...s,
  });
}
