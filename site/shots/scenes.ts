// The console's screenshots, one scene each: what GET /api/state answers, what each job's terminal shows, and where
// the page is. make site-shots shoots every scene into src/assets/shots/<name>.png. To add a screenshot, add fixture
// data and a scene here, then run make site-shots.
import type { Page } from "playwright";
import type { Display } from "../../web/src/generated/server";
import type { CapacityTest, CloudStatus, DisplayCheck, DisplayState, GitHubRepo, Passkeys, PushStatus, RemoteAccess, State, WorkerConnect, Workers } from "../../web/src/api";
import { account, ago, GB, issues, job, later, ORG, passkey, problem, remote, repo, spec, state, terminal, use, waiting, worker, workerMachine, workers } from "./fixtures.ts";

export interface Scene {
  name: string; // the PNG's name: src/assets/shots/<name>.png
  state: State; // GET /api/state
  terminals?: Record<string, string>; // what each job's terminal shows (by job id): text with ANSI escapes
  firstRun?: string; // what an account's first-run terminal shows
  page?: string; // the page's path; left out: / (the console)
  route?: string; // the page's route after the token, such as /settings; left out: the desktop
  viewport?: { width: number; height: number }; // left out: 1600 × 1000
  colorScheme?: "light" | "dark"; // left out: dark
  then?: (page: Page) => Promise<void>; // what to do on the page once it's loaded, before the shot (open a dialog, say)
  api?: Record<string, unknown>; // other GET answers, by path (/api/passkeys, say), and a POST's by "POST <path>"; left out: an empty success
}

// Terminal text: ESC sequences for the colours Claude Code's screen uses.
const dim = (s: string) => `\x1b[2m${s}\x1b[0m`;
const bold = (s: string) => `\x1b[1m${s}\x1b[0m`;
const green = (s: string) => `\x1b[32m${s}\x1b[0m`;
const blue = (s: string) => `\x1b[34m${s}\x1b[0m`;
const screen = (...lines: string[]) => lines.join("\r\n");

// inFront brings a window to the front by its title.
const inFront = (name: string) => async (page: Page) => {
  await page.getByRole("article", { name }).locator(".win-name").click();
};

// turnTo turns the side panel to a view: the browser a scene opens in has kept none, so the panel starts on Overview.
const turnTo = (view: "Repos" | "Terminals") => (page: Page) =>
  page.getByRole("navigation", { name: "Side panel views" }).getByRole("button", { name: view, exact: true }).click();

// A busy console: a few queue items, two jobs working, one waiting on you. Shown on Home.
const checkout = job("j1", "storefront", "issues", [212, 214], 18);
const invoices = job("j2", "billing-api", "spec", [57], 41, { account: "work" });
const search = waiting(job("j3", "storefront", "issues", [219], 9), "Run npm test -- search?", 2);

const busy: Scene = {
  name: "console-busy",
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 3,
        slotsHeld: 2,
        queue: [
          spec(205, "Saved carts"),
          issues([221, "Gift cards at checkout"], [222, "Show the gift card balance on the receipt"]),
          issues([224, "Search results lose their filters on Back"]),
        ],
        estimate: { rate: 1.6, workLeft: 4, held: 0, finish: later(150) },
      }),
      repo("billing-api", {
        account: "work",
        slotsHeld: 1,
        queue: [issues([61, "Retry failed webhooks with backoff"]), spec(63, "Usage-based plans")],
      }),
      repo("docs-site", { queue: [issues([18, "Dark mode for code blocks"])] }),
    ],
    jobs: [checkout, invoices, search.job],
    needsYou: [search.needsYou],
    accounts: [account("", 38, 52), account("work", 21, 44)],
    estimate: { rate: 1.6, finish: later(150), notEstimated: 0, noRate: 0, pausedRunning: 0, paused: 0, autoOff: 0 },
  }),
  terminals: {
    j1: screen(
      `${blue("●")} Gift card fields first, then the totals.`,
      "",
      `${green("●")} ${bold("Read")}(src/checkout/CheckoutForm.tsx)`,
      dim("  ⎿  Read 184 lines"),
      "",
      `${green("●")} ${bold("Update")}(src/checkout/totals.ts)`,
      dim("  ⎿  14 additions, 3 removals"),
      "",
      `${green("●")} ${bold("Bash")}(npm test -- checkout)`,
      dim("  ⎿  Tests: 42 passed, 42 total"),
      "",
      `${blue("✻")} Writing the receipt line… ${dim("(1m 12s)")}`,
    ),
    j2: screen(
      `${blue("●")} Invoices per billing period: the model first.`,
      "",
      `${green("●")} ${bold("Write")}(internal/invoice/invoice.go)`,
      dim("  ⎿  Wrote 96 lines to internal/invoice/invoice.go"),
      "",
      `${green("●")} ${bold("Bash")}(go test ./internal/invoice/...)`,
      dim("  ⎿  ok  internal/invoice  0.214s"),
      "",
      `${blue("✻")} Adding period boundaries… ${dim("(3m 40s)")}`,
    ),
    j3: screen(
      `${green("●")} ${bold("Update")}(src/search/filters.ts)`,
      dim("  ⎿  Updated src/search/filters.ts with 9 additions"),
      "",
      `╭──────────────────────────────────────────────╮`,
      `│ ${bold("Bash command")}                                 │`,
      `│                                              │`,
      `│   npm test -- search                         │`,
      `│                                              │`,
      `│ Do you want to proceed?                      │`,
      `│ ${blue("❯ 1. Yes")}                                     │`,
      `│   2. No, and tell Claude what to do          │`,
      `╰──────────────────────────────────────────────╯`,
    ),
  },
  then: async (page) => {
    await turnTo("Repos")(page);
    await inFront(checkout.name)(page);
  },
};

// The queue page: one repo's card, its filter, the queue's first 10 items (a spec and issue groups, one Auto waits on
// for a change) with Show all, Held out opened to show why, Skipped collapsed under its count, Triage opened, each issue with
// Start triage, one of them yours, Human and Waiting opened, each issue with Explain, one human issue yours, and Open pull
// requests opened: one a running job has, a draft, a fork's and a bot's.
const queue: Scene = {
  name: "queue",
  viewport: { width: 1100, height: 2720 },
  state: state({
    repos: [
      repo("storefront", {
        sessionsAtOnce: 2,
        queue: [
          spec(205, "Saved carts"),
          issues([221, "Gift cards at checkout"], [222, "Show the gift card balance on the receipt"]),
          issues([224, "Search results lose their filters on Back"]),
          { ...issues([229, "Lazy-load product images"]), waitsForChange: "storefront-issues-229" },
          issues([231, "Keep the cart across devices"]),
          issues([233, "Size guide on product pages"]),
          issues([234, "Email receipts as PDF"]),
          issues([236, "Sort reviews by most helpful"]),
          issues([238, "Hide sold-out sizes"]),
          issues([240, "Store pickup times"]),
          issues([241, "Coupon codes in the cart"]),
          issues([243, "Recently viewed products"]),
        ],
        held: [
          { number: 226, title: "Reorder from past orders", reason: "blocked by #225, which isn't labelled ready-for-agent" },
          { number: 228, title: "Wish list sharing", reason: "blocked by #212, which is in progress" },
        ],
        skipped: [issues([218, "Move the footer links into a menu"])],
        triage: [
          { number: 244, title: "Checkout button does nothing on Safari 17" },
          { number: 246, title: "Support Apple Pay?", mine: true },
        ],
        human: [
          { number: 198, title: "Sign up for the address lookup service", createdAt: ago(60 * 24 * 21), mine: true },
          { number: 227, title: "Try the checkout with a screen reader", createdAt: ago(60 * 24 * 6) },
        ],
        waiting: [{ number: 207, title: "Move to the payments API's new version once it is out", createdAt: ago(60 * 24 * 15) }],
        pullRequests: [
          { number: 248, title: "Gift cards at checkout", author: "alex", branch: "code-factory/storefront-issues-212", checks: "running", mine: true, job: "j1" },
          { number: 245, title: "Bump the payments SDK to 9.2", author: "dependabot[bot]", branch: "dependabot/payments-9.2", checks: "passing", review: "approved" },
          { number: 242, title: "Fix the currency on Swiss receipts", author: "mika-k", branch: "swiss-receipts", fork: true, checks: "failing", review: "changes-requested" },
          { number: 237, title: "Try a one-page checkout", author: "robin", branch: "one-page-checkout", draft: true, mine: true },
        ],
      }),
    ],
    accounts: [account("", 38, 52)],
  }),
  then: async (page) => {
    await turnTo("Repos")(page);
    await page.getByRole("button", { name: "Held out (2)" }).click();
    await page.getByRole("button", { name: "Triage (2)" }).click();
    await page.getByRole("button", { name: "Human (2)" }).click();
    await page.getByRole("button", { name: "Waiting (1)" }).click();
    await page.getByRole("button", { name: "Open pull requests (4)" }).click();
  },
};

// The jobs page: the side panel's Terminals view, with a job in each common state and a blank terminal open.
const listed = [
  job("j1", "storefront", "issues", [212, 214], 18),
  waiting(job("j2", "storefront", "issues", [219], 9), "Run npm test -- search?", 2).job,
  job("j3", "billing-api", "spec", [57], 95, {
    account: "work", status: "awaiting-merge", waiting: "its pull request waits for your Merge click", waitsOnYou: true, canMerge: true,
    pr: 64, prUrl: `https://github.com/${ORG}/billing-api/pull/64`,
  }),
  job("j4", "storefront", "issues", [216], 130, {
    status: "merged", live: false, pr: 231, prUrl: `https://github.com/${ORG}/storefront/pull/231`,
  }),
  job("j5", "docs-site", "issues", [15], 70, {
    status: "failed", live: false, failed: true, canResume: true,
    error: "its turn ended with no pull request from code-factory/docs-site-issues-15",
  }),
  job("j6", "billing-api", "issues", [59], 40, { account: "work", status: "stopped", live: false, canResume: true }),
];

const jobs: Scene = {
  name: "jobs",
  viewport: { width: 1400, height: 1800 },
  state: state({
    repos: [
      repo("storefront", { auto: true, sessionsAtOnce: 2, slotsHeld: 2, queue: [spec(205, "Saved carts")] }),
      repo("billing-api", { account: "work", queue: [] }),
      repo("docs-site", { queue: [] }),
    ],
    jobs: listed,
    needsYou: [
      { job: "j2", name: listed[1].name, repo: listed[1].repo, why: "Run npm test -- search?", since: ago(2), waitKind: "permission_prompt" },
      { job: "j3", name: listed[2].name, repo: listed[2].repo, why: "its pull request waits for your Merge click", since: ago(20), waitKind: "merge" },
    ],
    terminals: [terminal({ repo: `${ORG}/storefront`, name: "storefront-shell", created: ago(5), resources: use(0, 0.004) })],
    accounts: [account("", 38, 52), account("work", 21, 44)],
  }),
  terminals: {
    j1: busy.terminals!.j1,
    j2: busy.terminals!.j3,
    j3: screen(
      `${green("●")} ${bold("Bash")}(gh pr checks 64 --watch)`,
      dim("  ⎿  All checks were successful"),
      "",
      `${blue("●")} Pull request #64 is ready: checks green, review findings answered.`,
    ),
  },
  then: turnTo("Terminals"),
};

export const scenes: Scene[] = [busy, queue, jobs];

// Merging (the Merging page): one pull request awaiting your Merge click, one stuck merge, one job merging.
import type { Job } from "../../web/src/api";

// inNeedsYou is a job's entry in Needs you, from the job.
const inNeedsYou = (j: Job) => ({ job: j.id, name: j.name, repo: j.repo, why: j.waiting ?? "", since: j.since, waitKind: j.waitKind });

const awaiting = job("m1", "storefront", "issues", [212, 214], 64, {
  status: "awaiting-merge",
  waiting: "its pull request waits for your Merge click",
  waitKind: "flow",
  since: ago(6),
  pr: 231,
  prUrl: `https://github.com/${ORG}/storefront/pull/231`,
  waitsOnYou: true,
  canMerge: true,
});
const stuckWhy = "check Test still fails after three fix rounds (timeout in search.test.ts?)";
const stuck = job("m2", "billing-api", "spec", [57], 120, {
  account: "work",
  status: "merge-stuck",
  waiting: stuckWhy,
  waitKind: "flow",
  error: stuckWhy,
  since: ago(14),
  pr: 66,
  prUrl: `https://github.com/${ORG}/billing-api/pull/66`,
  failed: true,
  waitsOnYou: true,
  canMerge: true,
});
const merging = job("m3", "docs-site", "issues", [18], 35, {
  status: "merging",
  since: ago(3),
  pr: 20,
  prUrl: `https://github.com/${ORG}/docs-site/pull/20`,
});

scenes.push({
  name: "console-merging",
  state: state({
    repos: [
      repo("storefront", { queue: [issues([224, "Search results lose their filters on Back"])] }),
      repo("billing-api", { account: "work", queue: [spec(63, "Usage-based plans")] }),
      repo("docs-site", { merge: "auto", auto: true, slotsHeld: 1 }),
    ],
    jobs: [awaiting, stuck, merging],
    needsYou: [inNeedsYou(awaiting), inNeedsYou(stuck)],
    accounts: [account("", 38, 52), account("work", 21, 44)],
  }),
  terminals: {
    m1: screen(
      `${green("●")} Pull request #231 is ready: checks green, Claude review ✅ Ready to approve.`,
      "",
      dim("  https://github.com/acme/storefront/pull/231"),
    ),
    m2: screen(
      `${green("●")} ${bold("Bash")}(node scripts/merge-gate.ts 66)`,
      dim("  ⎿  gate: fix"),
      dim("     fix: check Test https://github.com/acme/billing-api/actions/runs/4182"),
      "",
      `${blue("●")} Three fix rounds used; Test still times out in search.test.ts.`,
      "",
      `MERGE STUCK: ${stuckWhy}`,
    ),
    m3: screen(
      `${blue("●")} Through the merge gate for #20.`,
      "",
      `${green("●")} ${bold("Bash")}(node scripts/wait-for-checks.ts 20)`,
      dim("  ⎿  checks: green"),
      "",
      `${green("●")} ${bold("Bash")}(node scripts/merge-gate.ts 20)`,
      dim("  ⎿  gate: pass"),
      "",
      `${blue("✻")} Squash-merging… ${dim("(12s)")}`,
    ),
  },
  then: async (page) => {
    await turnTo("Repos")(page);
    await inFront(merging.name)(page);
    await page.getByRole("button", { name: "2 need you" }).click();
    await page.getByRole("region", { name: "Needs you" }).waitFor();
  },
});

// Accounts and usage (the Accounts and usage page): two accounts, the work one over its usage cap, so Auto is paused
// in its repo; another repo's Auto rate, work left and finish estimate; a repo with Auto off, merged jobs of about 55m
// and a job started 17m ago, so its typical job length and running jobs' finish; and the sum over all three.
const capped = "the work account's 5-hour window is at 74% (the cap is 70%; it resets Mar 10 4:50 PM): Auto resumes by itself when it drops back";

scenes.push({
  name: "console-accounts",
  viewport: { width: 1600, height: 1800 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 2,
        slotsHeld: 1,
        queue: [spec(205, "Saved carts"), issues([224, "Search results lose their filters on Back"])],
        held: [{ number: 226, title: "Apple Pay at checkout", reason: "blocked by #205" }],
        estimate: { rate: 1.6, workLeft: 3, held: 1, finish: later(113) },
      }),
      repo("billing-api", {
        account: "work",
        auto: true,
        queue: [issues([61, "Retry failed webhooks with backoff"]), spec(63, "Usage-based plans")],
        pauses: [{ kind: "usage-cap", reason: capped, since: ago(12) }],
        estimate: { rate: 0.8, workLeft: 2, held: 0, why: "paused" },
      }),
      repo("docs-site", {
        queue: [issues([18, "Dark mode for code blocks"])],
        slotsHeld: 1,
        estimate: { autoOff: true, jobLength: 55 * 60, workLeft: 1, held: 0, finish: later(38) },
      }),
    ],
    jobs: [job("a1", "storefront", "issues", [212, 214], 22), job("a2", "docs-site", "issues", [15], 17)],
    accounts: [account("", 38, 52), account("work", 74, 61, { capped })],
    estimate: { rate: 2.4, finish: later(113), notEstimated: 0, noRate: 0, pausedRunning: 0, paused: 1, autoOff: 1 },
  }),
  terminals: {
    a1: screen(
      `${green("●")} ${bold("Bash")}(npm test -- checkout)`,
      dim("  ⎿  Tests: 42 passed, 42 total"),
      "",
      `${blue("✻")} Writing the receipt line… ${dim("(48s)")}`,
    ),
    a2: screen(
      `${green("●")} ${bold("Update")}(src/styles/code.css)`,
      dim("  ⎿  12 additions, 2 removals"),
      "",
      `${blue("✻")} Checking contrast in dark mode… ${dim("(31s)")}`,
    ),
  },
  // Only docs-site's panel starts open, as the repo of the latest started job, and shows the Auto-off estimate: open
  // the others to show a rate with its finish and the usage-cap pause, then hover the pause's ⚠ to show its reason, with the popover of
  // all repos' finish estimate open too.
  then: async (page) => {
    await turnTo("Repos")(page);
    await page.getByRole("button", { name: "acme/storefront", exact: true }).click();
    await page.getByRole("button", { name: "acme/billing-api", exact: true }).click();
    await page.getByRole("button", { name: /^All repos should finish/ }).click();
    await page.getByRole("button", { name: /^Auto paused: / }).hover();
  },
});

// A memory pause (Jobs, "Why isn't anything starting?"): this Mac's memory pressure is critical, so Auto starts nothing
// new in any repo, while the running jobs carry on.
scenes.push({
  name: "console-memory-pause",
  viewport: { width: 1600, height: 900 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 3,
        slotsHeld: 2,
        queue: [spec(205, "Saved carts"), issues([224, "Search results lose their filters on Back"])],
      }),
      repo("billing-api", { account: "work", auto: true, queue: [spec(63, "Usage-based plans")] }),
    ],
    jobs: [checkout, invoices],
    accounts: [account("", 38, 52), account("work", 21, 44)],
    autoHeld: true,
    memoryPausedOn: [""],
    machine: { cpuPercent: 61, memoryUsedBytes: Math.round(31.2 * GB), memoryTotalBytes: 32 * GB, pressure: "critical" },
  }),
  terminals: { j1: busy.terminals!.j1, j2: busy.terminals!.j2 },
  then: turnTo("Repos"),
});

// The memory pause on each machine (Where jobs run, "Memory pause on each machine"): two workers, the header's Machines chip
// red and naming box, opened to each machine's figures, box's red at critical pressure; Auto places nothing new on box
// while this Mac and mini carry on.
scenes.push({
  name: "workers-memory-pause",
  viewport: { width: 1600, height: 900 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 4,
        slotsHeld: 3,
        autoRunsOn: ["my-workers", "mac"],
        queue: [spec(205, "Saved carts"), issues([224, "Search results lose their filters on Back"])],
      }),
    ],
    jobs: [
      job("j1", "storefront", "issues", [212, 214], 18, { worker: "mini", resources: use(84, 1.9) }),
      job("j2", "storefront", "issues", [219], 9, { worker: "box", resources: use(112, 3.4) }),
      job("j3", "storefront", "spec", [201], 31, { resources: use(41, 1.2) }),
    ],
    accounts: [account("", 38, 52)],
    memoryPausedOn: ["box"],
    machine: { cpuPercent: 22, memoryUsedBytes: Math.round(14.8 * GB), memoryTotalBytes: 32 * GB, pressure: "normal" },
    workerMachines: [
      workerMachine({ worker: "mini", machine: { cpuPercent: 18, memoryUsedBytes: Math.round(7.1 * GB), memoryTotalBytes: 16 * GB, pressure: "normal" } }),
      workerMachine({
        worker: "box",
        machine: { cpuPercent: 71, memoryUsedBytes: Math.round(7.7 * GB), memoryTotalBytes: 8 * GB, pressure: "critical", level: "critical" },
      }),
    ],
  }),
  then: async (page) => {
    await turnTo("Repos")(page);
    await page.getByRole("button", { name: "Machines" }).click();
  },
});

// Remote access's Passkeys dialog (Remote access, "Passkeys at the Internet level"): one passkey in use, and one
// waiting for approval in the menu bar or the CLI.
scenes.push({
  name: "remote-passkeys",
  viewport: { width: 1400, height: 900 },
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
    remote: remote({ level: "LAN and Internet", internet: true }),
  }),
  api: {
    "/api/passkeys": {
      hostname: "factory.example.com",
      passkeys: [
        passkey({
          id: "k7f2", name: "Safari on iPhone", address: "203.0.113.24", hostname: "factory.example.com",
          added: ago(60 * 24 * 6), lastUsed: ago(35),
          push: [{ device: "Safari on iPhone", added: ago(60 * 24 * 5) }],
        }),
        passkey({
          id: "q81c", name: "Chrome on iPad", address: "198.51.100.7", hostname: "factory.example.com",
          added: ago(2), approved: false,
        }),
      ],
    } satisfies Passkeys,
  },
  then: async (page) => {
    await page.getByRole("button", { name: /Remote access/ }).click();
    await page.getByRole("button", { name: "Passkeys", exact: true }).click();
  },
});

// A phone's own push notifications (Using the console, "Push notifications"): the console opened at the Internet level,
// signed in with a passkey, in Settings' Remote access tab, where it offers to turn them on for this phone.
const internetSettings = { level: "LAN and Internet", hostname: "factory.example.com", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
scenes.push({
  name: "remote-push",
  viewport: { width: 390, height: 844 },
  route: "/settings/remote",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
    remote: remote({ level: "LAN and Internet", remote: true, terminal: false, push: true }),
  }),
  api: {
    "/api/workers": workers({ canEdit: false }),
    "/api/push": { publicKey: "BPublicVapidKey", on: false } satisfies PushStatus,
    "/api/remote-access": {
      settings: internetSettings,
      ownCert: false,
      canEdit: false,
      pending: null,
      passkeys: 1,
      approvedPasskeys: 1,
      internet: true,
      relay: { state: "" },
    } satisfies RemoteAccess,
  },
});

// The console's Remote access settings (Remote access, "In the console's Settings"): a first Internet setup saved in
// the console, at the operator's own hostname through the router, waiting for confirmation in the menu bar or the CLI.
const proposedFrom = { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
const proposedTo = { ...proposedFrom, level: "LAN and Internet", hostname: "factory.example.com" };
scenes.push({
  name: "remote-settings",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/remote",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
    remote: remote({ level: "LAN" }),
  }),
  api: {
    "/api/workers": workers(),
    "/api/remote-access": {
      settings: proposedFrom,
      ownCert: false,
      canEdit: true,
      pending: { id: "c1", from: proposedFrom, to: proposedTo, expires: later(4) },
      passkeys: 0,
      approvedPasskeys: 0,
      internet: false,
      relay: { state: "" },
    } satisfies RemoteAccess,
    "/api/cloud": { signedIn: false, accountPage: "https://cloud.example.net/account" } satisfies CloudStatus,
  },
  then: async (page) => {
    await page.getByRole("radio", { name: /^Your own hostname/ }).click();
    await page.getByLabel("Hostname", { exact: true }).fill(proposedTo.hostname);
    await page.getByRole("heading", { name: "Settings", exact: true }).click(); // no caret in the picture
  },
});

// The same behind a tunnel (the Cloudflare Tunnel page): on, with the entry for cloudflared's config.
const tunnelSettings = { ...proposedTo, level: "Internet", hostname: "console.example.net", listenPort: 8443, trustForwardedFor: true };
scenes.push({
  ...scenes.at(-1)!,
  name: "remote-tunnel",
  viewport: { width: 1400, height: 1000 },
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
    remote: remote({ level: "Internet", internet: true }),
  }),
  api: {
    ...scenes.at(-1)!.api,
    "/api/remote-access": {
      settings: tunnelSettings,
      ownCert: false,
      canEdit: true,
      pending: null,
      passkeys: 1,
      approvedPasskeys: 1,
      internet: true,
      relay: { state: "" },
      tunnelIngress: [
        "  - hostname: {hostname}", "    service: https://localhost:{port}", "    originRequest:", "      originServerName: {hostname}",
        "      caPool: /Users/alex/.config/code-factory/tunnel-ca.pem", "",
      ].join("\n"),
    } satisfies RemoteAccess,
  },
  then: (page) => page.getByRole("heading", { name: "Settings", exact: true }).click(), // no focus ring on the tab
});

// The relay link's QR code, as the server draws it (internal/server qrSVG): https://sam.relay.example.net at level M,
// one row of 29 modules to a hex number, the leftmost module the highest bit.
const relayQrRows = [
  "1fc9427f", "10518b41", "174b245d", "1742945d", "17569e5d", "10457f41", "1fd5557f", "00022a00", "15441912", "0c32b949",
  "08e57147", "17b3ded2", "18506ecb", "0e1361e9", "087f88fb", "0fac2b1a", "09eb19cb", "0a02b1cd", "115279b3", "0fa6d9aa",
  "15536bf0", "00136b17", "1fc2835b", "104b2f18", "175c19f2", "17403c34", "175e7039", "10471992", "1fddf7db",
];
const relayQr = (() => {
  const size = relayQrRows.length;
  const n = size + 8;
  let d = "";
  relayQrRows.forEach((row, y) => {
    const bits = parseInt(row, 16);
    for (let x = 0; x < size; x++) if (bits & (1 << (size - 1 - x))) d += `M${x + 4} ${y + 4}h1v1h-1z`;
  });
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${n} ${n}" shape-rendering="crispEdges"><rect width="${n}" height="${n}" fill="#fff"/><path fill="#000" d="${d}"/></svg>`;
})();

// The Relay level in the console's Remote access settings (Code Factory Cloud, "The Relay level"): this Mac signed in to Code
// Factory Cloud with an account that includes the relay, at LAN + Relay, the relay tunnel connected, with the relay
// link and its QR code, shown.
const relaySettings = { level: "LAN and Relay", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
scenes.push({
  name: "remote-relay",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/remote",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
    remote: remote({ level: "LAN and Relay" }),
  }),
  api: {
    "/api/workers": workers(),
    "/api/remote-access": {
      settings: relaySettings,
      ownCert: false,
      canEdit: true,
      pending: null,
      passkeys: 1,
      approvedPasskeys: 1,
      internet: false,
      relay: { state: "connected", hostname: "sam.relay.example.net" },
      relayQr,
    } satisfies RemoteAccess,
    "/api/cloud": {
      signedIn: true,
      account: { login: "sam", id: 1, relay: true, relayHostname: "sam.relay.example.net" },
      accountPage: "https://cloud.example.net/account",
    } satisfies CloudStatus,
  },
  then: (page) => page.getByRole("button", { name: "Show QR code" }).click(),
});

// The console's Workers settings (Worker troubleshooting, "The list of machines"): the Mac, a ready Mac mini running a job, a Linux box
// missing tmux and gh's sign-in, and an asleep Sprite. The mini is open: its account, its job, its two numbers and its
// buttons.
const checkedAt = ago(3);
scenes.push({
  name: "workers-settings",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/workers",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
  }),
  api: {
    "/api/workers": workers({
      aliases: ["box", "mini", "sprite"],
      workers: [
        worker({
          alias: "mini", sessionsAtOnce: 5, jobs: [checkout.name],
          readiness: { status: "ready", os: "darwin", arch: "arm64", cpus: 10, checked: checkedAt, githubLogin: "sam-dev",
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
        worker({ alias: "box", sessionsAtOnce: 2, readiness: { status: "not-ready", problems: [problem("tool", { tools: ["tmux"] }), problem("github-sign-in")], os: "linux", arch: "amd64", cpus: 4, checked: checkedAt } }),
        worker({
          alias: "sprite", sessionsAtOnce: 4,
          readiness: { status: "asleep", lastStatus: "ready", os: "linux", arch: "amd64", cpus: 8, checked: checkedAt,
            notes: ["This worker is a Fly Sprite that can't hold itself awake while it has jobs: while the Mac sleeps, a job there pauses once the Sprite's idle timeout runs out, and carries on when the Mac connects again. To keep jobs running, install fly on the Sprite and sign in to fly on the Mac (fly auth login), or start Code Factory with SPRITE_TOKEN set."] },
        }),
      ],
    }),
    "/api/remote-access": {
      settings: { level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 0, approvedPasskeys: 0, internet: false, relay: { state: "" },
    } satisfies RemoteAccess,
  },
  then: (page) => page.getByRole("button", { name: /^mini/ }).click(),
});

// A worker that needs the operator (Worker troubleshooting, "Needs you"): the box open, a missing tmux stopping its jobs, and as warnings
// one account signed out and one whose first-run setup isn't finished, each with the repos it holds back, and a third
// signed in to another organization than on the Mac; then the default account, which is fine. The command beside First
// run is shown.
scenes.push({
  ...scenes.at(-1)!,
  name: "workers-problems",
  api: {
    ...scenes.at(-1)!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "box", sessionsAtOnce: 2, setup: [{ step: "tools", state: "needs-you", blocks: true }],
          readiness: { status: "not-ready", os: "linux", arch: "amd64", cpus: 4, checked: checkedAt, githubLogin: "sam-dev",
            problems: [
              problem("tool", { tools: ["tmux"] }),
              problem("sign-in", { blocks: false, account: "work", repos: ["acme/storefront", "acme/api"] }),
              problem("first-run", { blocks: false, account: "ci", repos: ["acme/infra"] }),
              problem("other-login", { blocks: false, account: "client", login: { organization: "Acme" }, macLogin: { organization: "Globex" } }),
            ],
            accounts: [
              { name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" },
              { name: "work", dir: "~/.claude-work", signedIn: false, signIn: "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'" },
              { name: "ci", dir: "~/.claude-ci", signedIn: true, setup: "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-ci ~/.local/bin/claude'" },
              { name: "client", dir: "~/.claude-client", signedIn: true, signIn: "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-client ~/.local/bin/claude auth login'" },
            ] },
        }),
      ],
    }),
  },
  then: async (page) => {
    await page.getByRole("button", { name: /^box/ }).click();
    await page.getByRole("listitem").filter({ hasText: /^\s*Warning\s*ci:/ }).getByRole("button", { name: "Show command" }).click();
  },
});

// A capacity test that ended (Add a worker, "Test capacity"): the mini open, with the numbers of copies it ran, why it stopped and
// what it suggests.
scenes.push({
  ...scenes.find((s) => s.name === "workers-settings")!,
  name: "workers-capacity",
  api: {
    ...scenes.find((s) => s.name === "workers-settings")!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "mini", sessionsAtOnce: 1, implementersAtOnce: 4,
          readiness: { status: "ready", os: "darwin", arch: "arm64", cpus: 10, memory: 16 * GB, checked: checkedAt, githubLogin: "sam-dev",
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
      ],
    }),
    "/api/worker/capacity": {
      test: {
        phase: "done", stopped: "slow", suggested: { sessions: 2, implementers: 3 },
        rounds: [14.2, 14.4, 14.9, 15.8, 17.3, 19.6, 22.3].map((seconds, i) => ({
          copies: i + 1, seconds, memoryUsed: (4.1 + i) * GB, memoryTotal: 16 * GB, passed: i < 6,
        })),
      },
    } satisfies { test: CapacityTest },
  },
  then: (page) => page.getByRole("button", { name: /^mini/ }).click(),
});

// The Mac's own details (Add a worker, "Test this Mac"): the numbers suggested for it, and a capacity test that ended.
const MAC_8_16 = { suggested: { sessions: 2, implementers: 3 }, suggestedFrom: "8 CPUs and 16 GB of memory" };
scenes.push({
  ...scenes.find((s) => s.name === "workers-settings")!,
  name: "mac-capacity",
  route: "/settings/workers/mac",
  api: {
    ...scenes.find((s) => s.name === "workers-settings")!.api,
    "/api/workers": workers({ mac: { os: "darwin", arch: "arm64", cpus: 8, jobs: [], ...MAC_8_16 } }),
    "/api/machine/capacity": {
      test: {
        phase: "done", stopped: "memory", notStarted: 6, suggested: { sessions: 1, implementers: 5 },
        rounds: [14.2, 14.4, 14.9, 15.8, 17.3].map((seconds, i) => ({
          copies: i + 1, seconds, memoryUsed: (6.1 + i) * GB, memoryTotal: 16 * GB, passed: true,
        })),
      },
    } satisfies { test: CapacityTest },
  },
  then: undefined,
});

// The setup wizard's last step (Install, "First launch"): the first repo, and the Mac's numbers as suggested.
scenes.push({
  name: "setup-wizard",
  viewport: { width: 1100, height: 850 },
  state: { ...state({ repos: [], accounts: [], machine: { cpuPercent: 12, memoryUsedBytes: 7 * GB, memoryTotalBytes: 16 * GB, pressure: "normal" } }), config: { status: "missing" }, openAtLogin: true, canChooseFolder: true },
  api: {
    "/api/setup/default-account": account("", 0, 0),
    "/api/setup/claude-folders": [],
    "/api/setup/machine": MAC_8_16,
    "/api/github-repos": ["acme/storefront", "acme/payments", "acme/handbook", "sam-dev/dotfiles"].map((name) => ({ name, added: false })) satisfies GitHubRepo[],
  },
  then: async (page) => {
    await page.getByRole("button", { name: "Next" }).click();
    await page.getByRole("option", { name: "acme/storefront" }).click();
  },
});

// A wall display about to be set up on a worker in the console's Wall display settings (Wall display, "On a worker, from
// Settings"): the Pi chosen, with a warning, who can read the display token, and the first of the commands.
scenes.push({
  ...scenes.find((s) => s.name === "workers-settings")!,
  name: "workers-wall-display",
  route: "/settings/wall-display",
  api: {
    ...scenes.find((s) => s.name === "workers-settings")!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "shelf-pi", sessionsAtOnce: 1, implementersAtOnce: 2,
          readiness: { status: "ready", os: "linux", arch: "arm64", cpus: 4, memory: 8 * GB, checked: checkedAt, githubLogin: "sam-dev",
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
      ],
    }),
    "/api/remote-access": {
      settings: { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 0, approvedPasskeys: 0, internet: false, relay: { state: "" },
      displayTokenMade: ago(60 * 24), displayTheme: "device", nightHours: { from: "22:00", to: "07:00" },
    } satisfies RemoteAccess,
    "POST /api/worker/display/check": {
      check: {
        missing: [],
        warnings: [{ kind: "blanking", text: "Its screen goes blank after a while.", fix: "On shelf-pi, run sudo raspi-config and turn off Display Options › Screen Blanking." }],
        address: "http://studio.local:7391/display",
        plan: { id: "p", commands: [
          { tools: ["Close the wall display that is open, if one is"], command: "cd ~/.code-factory/wall-display 2>/dev/null && [ -e lock ] || exit 0\nflock -s -n lock true && exit 0\np=$(cat pid) && kill \"$p\"" },
          { tools: ["Make its folder, private to the user"], command: "umask 077 && mkdir -p ~/.code-factory/wall-display ~/.config/autostart && chmod 700 ~/.code-factory/wall-display" },
        ] },
      },
    } satisfies { check: DisplayCheck },
  },
  then: async (page) => {
    await page.getByLabel("Worker", { exact: true }).selectOption("shelf-pi");
    await page.getByRole("button", { name: /^Set up/ }).click();
    await page.getByText("can read the display token").scrollIntoViewIfNeeded();
  },
});

// The console's Wall display settings (Wall display, "Its settings"): what every wall display shares, and a Pi that has one.
scenes.push({
  ...scenes.find((s) => s.name === "workers-wall-display")!,
  name: "settings-wall-display",
  api: {
    ...scenes.find((s) => s.name === "workers-wall-display")!.api,
    "/api/workers": workers({
      workers: [
        worker({ alias: "hall-pi", wallDisplay: "set-up", readiness: { status: "ready", os: "linux", arch: "arm64", cpus: 4, checked: checkedAt } }),
        worker({ alias: "shelf-pi", readiness: { status: "ready", os: "linux", arch: "arm64", cpus: 4, checked: checkedAt } }),
      ],
    }),
    "/api/worker/display/state": { state: { browser: "open", lastRead: ago(0) } } satisfies { state: DisplayState },
  },
  then: (page) => page.getByText("Its browser is open.").waitFor(),
});

// A worker being signed in to GitHub (Worker sign-ins and security, "GitHub on a worker"): the box open, with the one-time code to enter there.
const boxSignIn = { login: { worker: "box", configDir: "", phase: "waiting", url: "https://github.com/login/device", code: "8F43-6FCF" } };
scenes.push({
  ...scenes.find((s) => s.name === "workers-settings")!,
  name: "workers-github",
  api: {
    ...scenes.find((s) => s.name === "workers-settings")!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "box", sessionsAtOnce: 2, setup: [{ step: "github", state: "needs-you", blocks: true }],
          readiness: { status: "not-ready", os: "linux", arch: "amd64", cpus: 4, checked: checkedAt, problems: [problem("github-sign-in")],
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
      ],
    }),
    "/api/worker/github": boxSignIn,
  },
  then: async (page) => {
    await page.getByRole("button", { name: /^box/ }).click();
    await page.getByRole("link", { name: "Open GitHub's sign-in page" }).waitFor(); // it is under way already
  },
});

// A worker whose GitHub sign-in can't push to one of the repos that may run there (Worker sign-ins and security, "Sign in with a token"): the box
// open, with the box to paste a token in.
scenes.push({
  ...scenes.at(-1)!,
  name: "workers-token",
  api: {
    ...scenes.at(-1)!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "box", sessionsAtOnce: 2,
          readiness: { status: "ready", os: "linux", arch: "amd64", cpus: 4, checked: checkedAt, githubLogin: "sam-dev",
            problems: [problem("github-push", { blocks: false, repos: ["acme/api"] })],
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
      ],
    }),
    "/api/worker/github": { login: { worker: "box", configDir: "", phase: "" } },
  },
  then: async (page) => {
    await page.getByRole("button", { name: /^box/ }).click();
    await page.getByRole("button", { name: "Use a token instead" }).click();
  },
});

// An account's first-run setup being finished in its row (Worker sign-ins and security, "Finish the first-run setup"): the box open, with claude's
// theme picker in the terminal.
scenes.push({
  ...scenes.at(-1)!,
  name: "workers-first-run",
  api: {
    ...scenes.at(-1)!.api,
    "/api/workers": workers({
      workers: [
        worker({
          alias: "box", sessionsAtOnce: 2,
          readiness: { status: "ready", os: "linux", arch: "amd64", cpus: 4, checked: checkedAt, githubLogin: "sam-dev",
            problems: [problem("first-run", { blocks: false, account: "ci", repos: ["acme/infra"] })],
            accounts: [
              { name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" },
              { name: "ci", dir: "~/.claude-ci", signedIn: true, setup: "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-ci ~/.local/bin/claude'" },
            ] },
        }),
      ],
    }),
  },
  firstRun: screen(
    `${blue("✻")} ${bold("Welcome to Claude Code")}`,
    "",
    ` ${bold("Let's get started.")}`,
    "",
    ` ${bold("Choose the text style that looks best with your terminal")}`,
    dim(" To change this later, run /theme"),
    "",
    ` ${blue("❯ 1. Dark mode")} ${green("✔")}`,
    "   2. Light mode",
    "   3. Dark mode (colorblind-friendly)",
    "   4. Light mode (colorblind-friendly)",
  ),
  then: async (page) => {
    await page.getByRole("button", { name: /^box/ }).click();
    await page.getByRole("button", { name: "First run" }).click();
    await page.getByRole("button", { name: "Close terminal" }).scrollIntoViewIfNeeded();
  },
});

// A new worker's setup checklist (Add a worker, "The setup checklist"): connected and its repos chosen, with Tools open on what the
// machine lacks and the commands Install would run, those that use sudo marked, and GitHub and the accounts waiting for it.
scenes.push({
  name: "workers-setup",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/workers",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
  }),
  api: {
    "/api/workers": workers({
      repos: [{ name: `${ORG}/storefront`, autoRunsOn: ["my-workers", "mac"] }, { name: `${ORG}/billing-api`, autoRunsOn: ["mac"] }],
      workers: [
        worker({
          alias: "box", sessionsAtOnce: 1, implementersAtOnce: 4, settingUp: true,
          readiness: { status: "not-ready", os: "linux", arch: "amd64", cpus: 4, memory: 8 * 1024 ** 3, checked: checkedAt },
          setup: [
            { step: "connect", state: "done" },
            { step: "repos", state: "done" },
            {
              step: "tools", state: "needs-you", blocks: true,
              problems: [problem("tool", { tools: ["tmux"] }), problem("tool", { tools: ["git"] }), problem("tool", { tools: ["claude"] })],
              plan: {
                id: "plan",
                commands: [
                  { tools: ["tmux", "git"], command: "sudo -n apt-get update", sudo: true },
                  { tools: ["tmux", "git"], command: "sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y tmux git", sudo: true },
                  { tools: ["claude"], command: "curl --proto '=https' -f#Lo claude-install.sh https://claude.ai/install.sh" },
                  { tools: ["claude"], command: "bash claude-install.sh" },
                ],
              },
            },
            { step: "github", state: "waiting", waitsFor: "tools" },
            { step: "accounts", state: "waiting", waitsFor: "tools", accounts: [{ name: "", repos: [`${ORG}/storefront`], state: "waiting" }] },
            { step: "capacity", state: "done" },
          ],
        }),
      ],
    }),
    "/api/remote-access": {
      settings: { level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 0, approvedPasskeys: 0, internet: false, relay: { state: "" },
    } satisfies RemoteAccess,
  },
  then: async (page) => {
    await page.getByRole("button", { name: /^box/ }).click();
    await page.getByRole("button", { name: "Install", exact: false }).first().click();
  },
});

// Adding a machine by its address (Add a worker, "Connect the machine"): the machine has answered, and its host key's fingerprint waits
// to be confirmed.
scenes.push({
  name: "workers-connect",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/workers",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
  }),
  api: {
    "/api/workers": workers({}),
    "POST /api/worker/connect": {
      outcome: "confirm",
      hostKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ3KhXdTwQp0kCRZrWXHwH9sBLhGRYhUfBCtbdNTPR4P",
      keyType: "ED25519",
      fingerprint: "SHA256:C3GNc+9pVzFjQjBokKIJ4mmI0IUDXh0f/bZpspj5V5k",
    } satisfies WorkerConnect,
    "/api/remote-access": {
      settings: { level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 0, approvedPasskeys: 0, internet: false, relay: { state: "" },
    } satisfies RemoteAccess,
  },
  then: async (page) => {
    await page.getByRole("button", { name: "Add a machine" }).click();
    await page.getByLabel("Name").fill("mini");
    await page.getByLabel("Address").fill("mini.local");
    await page.getByLabel("User").fill("sam");
    await page.getByRole("button", { name: "Connect", exact: true }).click();
    await page.getByRole("button", { name: "Yes, connect" }).scrollIntoViewIfNeeded();
  },
});

// Cloud workers in the console's Workers settings (Code Factory Cloud, "Add a cloud worker"): this Mac signed in to Code Factory Cloud
// with an account that includes up to 3, one cloud worker ready, running a job, with its usage this month, one being
// made, and Add a machine open, with Add cloud worker in it.
scenes.push({
  name: "workers-cloud",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/workers",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
  }),
  api: {
    "/api/workers": workers({
      aliases: ["mini"],
      cloud: { included: true, limit: 3 },
      workers: [
        worker({
          alias: "forge", cloud: true, sessionsAtOnce: 4, jobs: [checkout.name], usageCents: 1840,
          readiness: { status: "ready", os: "linux", arch: "amd64", cpus: 8, checked: checkedAt,
            accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
        }),
        worker({ alias: "anvil", cloud: true, sessionsAtOnce: 4, state: "creating" }),
      ],
    }),
    "/api/remote-access": {
      settings: { level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 0, approvedPasskeys: 0, internet: false, relay: { state: "" },
    } satisfies RemoteAccess,
  },
  then: (page) => page.getByRole("button", { name: "Add a machine" }).click(),
});

// The console's Cloud settings (Code Factory Cloud, "Signing in to Code Factory Cloud"): an account that
// includes cloud workers, their usage this month against the spend cap, and where the Code Factory GitHub App is
// installed.
scenes.push({
  name: "cloud-settings",
  viewport: { width: 1400, height: 1000 },
  route: "/settings/cloud",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] })],
    accounts: [account("", 38, 52)],
  }),
  api: {
    "/api/workers": workers(),
    "/api/remote-access": {
      settings: { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      ownCert: false, canEdit: true, pending: null, passkeys: 1, approvedPasskeys: 1, internet: false, relay: { state: "" },
    } satisfies RemoteAccess,
    "/api/cloud": {
      signedIn: true,
      account: {
        login: "sam", id: 1, relay: true, relayHostname: "sam.relay.example.net", workers: true, workerLimit: 3, spendCapCents: 5000, usageCents: 2315,
        app: { installed: true, repos: [`${ORG}/storefront`, `${ORG}/billing-api`], installUrl: "https://github.com/apps/code-factory/installations/new" },
      },
      accountPage: "https://cloud.example.net/account",
    } satisfies CloudStatus,
  },
  then: (page) => page.getByRole("button", { name: "Sign out" }).scrollIntoViewIfNeeded(),
});

// Placement (Where jobs run, "Start by hand"): a repo with Auto on, on My workers first, its next job and its By hand on menu
// both on Auto's pick (the Mac mini with the most free slots). The box isn't ready.
scenes.push({
  name: "workers-placement",
  viewport: { width: 1100, height: 700 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 4,
        slotsHeld: 2,
        autoRunsOn: ["my-workers", "mac"],
        machines: [
          { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 1 },
          { worker: "mini", kind: "my-workers", sessionsAtOnce: 5, slotsHeld: 1, pick: true },
          { worker: "box", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, why: "it isn't ready: it needs tmux, gh sign-in" },
        ],
        queue: [
          spec(205, "Saved carts"),
          issues([221, "Gift cards at checkout"], [222, "Show the gift card balance on the receipt"]),
          issues([224, "Search results lose their filters on Back"]),
        ],
      }),
    ],
    jobs: [
      job("j1", "storefront", "issues", [212, 214], 18, { worker: "mini" }),
      job("j2", "storefront", "issues", [219], 9),
    ],
    accounts: [account("", 38, 52)],
  }),
  then: turnTo("Repos"),
});

// A repo's settings (Where jobs run, "Tools a repo needs"): its form, with Issues per group, Commands its jobs need on a
// worker over their hints, and its Install commands open: one given, and one needed.
scenes.push({
  name: "repo-settings",
  viewport: { width: 1100, height: 1700 },
  state: state({
    repos: [
      repo("storefront", {
        sessionsAtOnce: 4,
        autoRunsOn: ["my-workers", "mac"],
        workerTools: ["just", "go", "make", "protoc"],
        toolChecks: {
          have: ["curl", "go", "jq", "make", "python3"],
          tools: { just: { needsCommand: ["mini"] }, go: {}, make: {}, protoc: { needsCommand: ["mini"] } },
        },
        workerToolInstalls: { just: "curl -fsSL https://just.systems/install.sh | bash -s -- --to ~/.local/bin" },
        machines: [
          { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
          { worker: "mini", kind: "my-workers", sessionsAtOnce: 5, slotsHeld: 0, pick: true },
        ],
        queue: [spec(205, "Saved carts")],
      }),
    ],
    accounts: [account("", 38, 52)],
  }),
  then: async (page) => {
    await turnTo("Repos")(page);
    await page.getByRole("button", { name: `Settings for ${ORG}/storefront` }).click();
    await page.getByRole("button", { name: /^Install commands/ }).click();
  },
});

// Settings' tabs: Accounts and Repos alongside the Workers and Remote access scenes above, then each of the four
// again at a phone's width, where Settings fills the screen, the tab bar at the top and Close at the bottom.
const scene = (name: string): Scene => {
  const s = scenes.find((x) => x.name === name);
  if (!s) throw new Error(`no scene ${name}`);
  return s;
};
const settingsState = state({
  repos: [
    repo("storefront", { queue: [spec(205, "Saved carts")] }),
    repo("billing-api", { account: "work" }),
    repo("docs-site"),
  ],
  accounts: [account("", 38, 52), account("work", 21, 44)],
});
scenes.push(
  { name: "settings-accounts", viewport: { width: 1400, height: 1000 }, route: "/settings/accounts", state: settingsState, api: scene("workers-settings").api },
  { name: "settings-repos", viewport: { width: 1400, height: 1000 }, route: "/settings/repos", state: settingsState, api: scene("workers-settings").api },
);
const PHONE = { width: 390, height: 844 };
for (const name of ["settings-accounts", "settings-repos", "workers-settings", "workers-problems", "remote-settings"]) {
  scenes.push({ ...scene(name), name: `${name}-phone`, viewport: PHONE });
}

// A remote device's Accounts (Remote access, "What a remote device can and can't do"): a phone at the LAN level with
// the live terminal off. No Add account, the config folder read-only with where it changes, and the signed-out work
// account saying where to sign it in, in place of Sign in.
scenes.push({
  name: "remote-device-accounts",
  viewport: PHONE,
  route: "/settings/accounts",
  state: state({
    repos: [repo("storefront", { queue: [spec(205, "Saved carts")] }), repo("billing-api", { account: "work" })],
    accounts: [account("", 38, 52), account("work", 0, 0, {
      loggedIn: false, plan: undefined, loginEndsAt: undefined, usage: [], noCap: true,
      signIn: "the work account isn't signed in: use Sign in beside it in the console, and Auto resumes by itself",
    })],
    remote: remote({ level: "LAN", remote: true, terminal: false }),
  }),
  api: {
    ...scene("workers-settings").api,
    "/api/workers": workers({ canEdit: false }),
  },
});

// Overview, a phone's first tab (Using the console, "On a phone"), with something in every section: a permission prompt and a pull
// request that wait on you, a job on the Mac and one on a worker, a failed job, what is up next in each repo, the
// human issues of two repos, an account at its usage cap and a busy worker. Tall enough to show it whole.
const overviewWaits = [
  waiting(job("o1", "storefront", "issues", [219], 26, { title: "Search results lose their filters on Back" }), "Run npm test -- search?", 12),
  waiting(
    job("o2", "docs-site", "issues", [18], 64, {
      title: "Dark mode for code blocks", status: "awaiting-merge", canMerge: true, pr: 20, prUrl: `https://github.com/${ORG}/docs-site/pull/20`,
    }),
    "its pull request waits for your Merge click", 4, "flow",
  ),
];
scenes.push({
  name: "overview-phone",
  viewport: { width: 390, height: 1845 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 3,
        slotsHeld: 2,
        queue: [spec(205, "Saved carts")],
        human: [
          { number: 198, title: "Sign up for the address lookup service", createdAt: ago(60 * 24 * 21) },
          { number: 227, title: "Try the checkout with a screen reader", createdAt: ago(60 * 24 * 6) },
        ],
      }),
      repo("billing-api", {
        account: "work",
        slotsHeld: 1,
        queue: [issues([61, "Retry failed webhooks with backoff"])],
        human: [{ number: 52, title: "Check the new invoice layout with finance", createdAt: ago(60 * 24 * 9) }],
      }),
      repo("docs-site", { queue: [issues([23, "Search the docs by version"])] }),
    ],
    jobs: [
      job("o5", "docs-site", "issues", [15], 190, {
        title: "Broken links on the changelog page", status: "failed", live: false, failed: true, canResume: true,
        error: "its turn ended with no pull request from code-factory/docs-site-issues-15",
      }),
      job("o4", "billing-api", "spec", [57], 101, { title: "Invoices per billing period", account: "work", worker: "forge" }),
      ...overviewWaits.map((w) => w.job),
      job("o3", "storefront", "issues", [212, 214], 18, { title: "Gift cards at checkout" }),
    ],
    needsYou: overviewWaits.map((w) => w.needsYou),
    upNext: [
      { repo: `${ORG}/storefront`, numbers: [205], title: "Saved carts", auto: "on" },
      { repo: `${ORG}/billing-api`, numbers: [61], title: "Retry failed webhooks with backoff", auto: "off" },
      { repo: `${ORG}/docs-site`, numbers: [23], title: "Search the docs by version", auto: "off" },
    ],
    accounts: [account("", 38, 52), account("work", 74, 61, { capped })],
    workerHealth: [{ worker: "forge", kind: "own", health: "ok" }, { worker: "mini", kind: "own", health: "ok" }],
    workerMachines: [
      workerMachine({ worker: "forge", machine: { cpuPercent: 91, memoryUsedBytes: 38 * GB, memoryTotalBytes: 64 * GB, level: "warn" } }),
      workerMachine({ worker: "mini", machine: { cpuPercent: 7, memoryUsedBytes: 5 * GB, memoryTotalBytes: 16 * GB } }),
    ],
  }),
});

// halfHour is a wall display's graph: a point for each 30 seconds, the last one now, with a gap.
const halfHour = (at: (i: number) => number, now: number) =>
  Array.from({ length: 60 }, (_, i) => (i === 59 ? now : i > 19 && i < 24 ? null : Math.round(at(i))));

// The wall display (Wall display), at the size it is made for: on the worker forge: two jobs at
// work, one failed, what is up next, and forge's last half hour, with a gap where it couldn't be reached.
scenes.push({
  name: "wall-display",
  page: "/display",
  viewport: { width: 800, height: 480 },
  state: state({ repos: [] }),
  api: {
    "/api/display": {
      answeredAt: "2026-03-10T14:30:00Z",
      theme: "device",
      dimmed: false,
      page: "shot",
      needsYou: [],
      needsYouCount: 0,
      running: [
        { repo: `${ORG}/storefront`, numbers: [212, 214], title: "Gift cards at checkout", status: "working", seconds: 18 * 60 },
        { repo: `${ORG}/billing-api`, numbers: [57], title: "Invoices per billing period", worker: "forge", workerKind: "own", status: "merging", seconds: 101 * 60 },
      ],
      runningCount: 2,
      finish: "2026-03-10T15:04:00Z",
      failed: [{ repo: `${ORG}/docs-site`, title: "Dark mode for code blocks" }],
      failedCount: 1,
      upNext: [
        { repo: `${ORG}/storefront`, numbers: [205], title: "Saved carts", auto: "on" },
        { repo: `${ORG}/billing-api`, numbers: [61], title: "Retry failed webhooks with backoff", auto: "off" },
        { repo: `${ORG}/docs-site`, numbers: [18], title: "Search the docs by version", auto: "off" },
      ],
      upNextCount: 3,
      autoPaused: false,
      accounts: [
        { name: "", left: [{ window: "five_hour", percent: 62 }, { window: "seven_day", percent: 48 }] },
        { name: "work", left: [{ window: "five_hour", percent: 79 }, { window: "seven_day", percent: 56 }] },
      ],
      accountCount: 2,
      workers: [
        { name: "forge", kind: "own", health: "ok", figures: { cpu: 64, memory: 58 } },
        { name: "mini", kind: "own", health: "ok", figures: { cpu: 7, memory: 31 } },
      ],
      workerCount: 2,
      mac: { cpu: 22, memory: 47 },
      graph: {
        worker: "forge",
        cpu: halfHour((i) => 38 + 24 * Math.sin(i / 5) + 9 * Math.sin(i * 1.9), 64),
        memory: halfHour((i) => 40 + i * 0.3 + 3 * Math.sin(i / 3), 58),
      },
    } satisfies Display,
  },
});

// The same display while something waits on you (Wall display, "What it shows"): Needs you over all but the foot.
const wallDisplay = scenes.find((s) => s.name === "wall-display")!;
scenes.push({
  ...wallDisplay,
  name: "wall-display-needs-you",
  api: {
    "/api/display": {
      ...(wallDisplay.api!["/api/display"] as Display),
      needsYou: [
        { repo: `${ORG}/storefront`, numbers: [212, 214], title: "Gift cards at checkout", wait: "question", seconds: 12 * 60 },
        { repo: `${ORG}/docs-site`, numbers: [15], title: "Dark mode for code blocks", wait: "permission", seconds: 4 * 60 },
      ],
      needsYouCount: 2,
      running: [{ repo: `${ORG}/billing-api`, numbers: [57], title: "Invoices per billing period", worker: "forge", workerKind: "own", status: "merging", seconds: 101 * 60 }],
      runningCount: 1,
      failed: [],
      failedCount: 0,
    } satisfies Display,
  },
});

// Set up a cloud worker, a scene for each of its steps on a screen of Code Factory's own; the
// account page's two pictures aren't scenes: Code Factory Cloud's page isn't in this repo.
const cloudTab = (name: string, cloud: CloudStatus, then: Scene["then"]): Scene => ({
  ...scene("cloud-settings"),
  name,
  api: { ...scene("cloud-settings").api, "/api/cloud": cloud },
  then,
});
const cloudAccountPage = "https://cloud.example.net/account";
const newAccount = {
  login: "sam", id: 1, relay: true, relayHostname: "sam.relay.example.net", workers: true, workerLimit: 3, spendCapCents: 5000, usageCents: 0,
  app: { installed: false, repos: [], installUrl: "https://github.com/apps/code-factory/installations/new" },
};
const signedIn = (page: Page) => page.getByRole("button", { name: "Sign out" }).waitFor();
scenes.push(
  // "Sign this Mac in": the code to enter on GitHub's page, then the account, with its cloud workers and no repos yet.
  cloudTab(
    "cloud-worker-sign-in",
    { signedIn: false, accountPage: cloudAccountPage, macName: "Sam's MacBook Pro", signIn: { state: "pending", userCode: "WDJB-MJHT", verificationUri: "https://github.com/login/device" } },
    (page) => page.getByText("WDJB-MJHT").waitFor(),
  ),
  cloudTab(
    "cloud-worker-signed-in",
    { signedIn: true, account: newAccount, accountPage: cloudAccountPage },
    signedIn,
  ),
  // "Choose the repos": the same new account, with the App installed.
  cloudTab(
    "cloud-worker-app",
    { signedIn: true, account: { ...newAccount, app: { ...newAccount.app, installed: true, repos: [`${ORG}/storefront`, `${ORG}/billing-api`] } }, accountPage: cloudAccountPage },
    signedIn,
  ),
);

// forge as Settings › Workers shows it at each point of its setup. Its repos: storefront may run on cloud workers, billing-api not.
type WorkerView = Parameters<typeof worker>[0];
type Setup = NonNullable<WorkerView>["setup"];
const forgeScene = (name: string, forge: WorkerView | null, then: Scene["then"], more: Partial<Scene> = {}): Scene => ({
  ...scene("workers-cloud"),
  name,
  ...more,
  api: {
    ...scene("workers-cloud").api,
    "/api/workers": workers({
      cloud: { included: true, limit: 3 },
      repos: [{ name: `${ORG}/storefront`, autoRunsOn: ["cloud-workers", "mac"] }, { name: `${ORG}/billing-api`, autoRunsOn: ["mac"] }],
      workers: forge ? [worker({ alias: "forge", cloud: true, settingUp: true, sessionsAtOnce: 2, implementersAtOnce: 3, ...forge })] : [],
    }),
    ...more.api,
  },
  then,
});
const openForge = (page: Page) => page.getByRole("button", { name: /^forge/ }).click();
const forgeMachine = { os: "linux", arch: "amd64", cpus: 8, memory: 16 * GB, checked: checkedAt } as const;
const forgeSteps = (accounts: NonNullable<Setup>[number]): Setup => [
  { step: "connect", state: "done" },
  { step: "repos", state: "done" },
  { step: "tools", state: "done" },
  accounts,
  { step: "capacity", state: "done", suggested: { sessions: 2, implementers: 3 } },
];
const forgeNeeds = (kind: "sign-in" | "first-run"): WorkerView => {
  const problems = [problem(kind, { account: "", repos: [`${ORG}/storefront`] })];
  return {
    readiness: {
      ...forgeMachine, status: "not-ready", problems,
      accounts: [{
        name: "", dir: "~/.claude", signedIn: kind === "first-run",
        ...(kind === "sign-in" ? { signIn: "ssh -t forge '~/.local/bin/claude auth login'" } : { setup: "ssh -t forge '~/.local/bin/claude'" }),
      }],
    },
    setup: forgeSteps({ step: "accounts", state: "needs-you", blocks: true, problems, accounts: [{ name: "", repos: [`${ORG}/storefront`], state: kind }] }),
  };
};
scenes.push(
  // "Add the worker": its name typed in, then the new worker while Code Factory Cloud makes it.
  forgeScene("cloud-worker-add", null, async (page) => {
    await page.getByRole("button", { name: "Add a machine" }).click();
    const form = page.getByRole("form", { name: "Add cloud worker" });
    await form.getByLabel("Name").fill("forge");
    await form.getByRole("button", { name: "Add cloud worker" }).scrollIntoViewIfNeeded();
  }),
  forgeScene(
    "cloud-worker-creating",
    {
      state: "creating", sessionsAtOnce: 1, implementersAtOnce: 5,
      setup: [
        { step: "connect", state: "waiting" },
        { step: "repos", state: "needs-you" },
        { step: "tools", state: "waiting", waitsFor: "connect" },
        { step: "accounts", state: "waiting", waitsFor: "connect" },
        { step: "capacity", state: "waiting", waitsFor: "connect" },
      ],
    },
    async (page) => {
      await openForge(page);
      await page.getByRole("button", { name: /^Repos Needs you/ }).click(); // closed: the next picture is of it
    },
  ),
  // "Go through the setup checklist": Repos with Cloud workers on for storefront, the account's sign-in, its first run.
  forgeScene("cloud-worker-repos", forgeNeeds("sign-in"), async (page) => {
    await openForge(page);
    await page.getByRole("button", { name: /^Claude accounts/ }).click();
    await page.getByRole("button", { name: /^Repos Done/ }).click();
  }),
  forgeScene("cloud-worker-claude", forgeNeeds("sign-in"), openForge, {
    api: { "/api/login": { login: { worker: "forge", configDir: "~/.claude", phase: "waiting", url: "https://claude.ai/oauth/authorize" } } },
  }),
  forgeScene("cloud-worker-first-run", forgeNeeds("first-run"), async (page) => {
    await openForge(page);
    await page.getByRole("button", { name: "First run" }).click();
    await page.getByRole("button", { name: "Close terminal" }).scrollIntoViewIfNeeded();
  }, { firstRun: scene("workers-first-run").firstRun }),
  // "Finish": every step done, with Capacity open and Finish under them.
  forgeScene(
    "cloud-worker-finish",
    {
      canFinish: true,
      readiness: { ...forgeMachine, status: "ready", accounts: [{ name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" }] },
      setup: forgeSteps({ step: "accounts", state: "done", accounts: [{ name: "", repos: [`${ORG}/storefront`], state: "ready" }] }),
    },
    async (page) => {
      await openForge(page);
      await page.getByRole("button", { name: /^Capacity/ }).click();
      await page.getByRole("button", { name: "Finish", exact: true }).scrollIntoViewIfNeeded();
    },
  ),
);

// "See a first job run there": the repo's card, Cloud workers first in its order, By hand on set to forge, and a job there.
scenes.push({
  name: "cloud-worker-job",
  viewport: { width: 1400, height: 700 },
  state: state({
    repos: [
      repo("storefront", {
        auto: true,
        sessionsAtOnce: 2,
        slotsHeld: 1,
        autoRunsOn: ["cloud-workers", "mac"],
        machines: [
          { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
          { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 2, slotsHeld: 1, pick: true },
        ],
        queue: [spec(205, "Saved carts"), issues([224, "Search results lose their filters on Back"])],
      }),
    ],
    jobs: [job("j1", "storefront", "issues", [212, 214], 4, { worker: "forge" })],
    workerHealth: [{ worker: "forge", kind: "cloud", health: "ok" }],
    accounts: [account("", 38, 52)],
  }),
  terminals: { j1: busy.terminals!.j1 },
  then: async (page) => {
    await turnTo("Repos")(page);
    await page.getByLabel("By hand on").first().selectOption("forge");
  },
});

// What a scene's Settings say of its workers, the console behind them says too: each worker in Overview's Machines, as
// the server works its health out (internal/server's workerHealth), with made-up figures for a ready one, and the jobs on it.
const health = (w: Workers["workers"][number]) => {
  const { status, lastStatus } = w.readiness ?? {};
  const last = status === "asleep" ? (lastStatus ?? status) : status;
  if (w.settingUp) return "setting-up";
  if (w.state) return w.state === "failed" ? "problem" : "checking";
  if (!last) return "checking";
  return last === "ready" || last === "asleep" ? "ok" : "problem";
};
scenes.forEach((s, i) => {
  const listed = (s.api?.["/api/workers"] as Workers | undefined)?.workers ?? [];
  if (listed.length === 0) return;
  scenes[i] = {
    ...s,
    state: {
      ...s.state,
      jobs: [
        ...s.state.jobs,
        ...listed.filter((w) => w.jobs.includes(checkout.name)).map((w) => ({ ...checkout, title: "Gift cards at checkout", worker: w.alias })),
      ],
      workerHealth: listed.map((w) => ({ worker: w.alias, kind: w.cloud ? "cloud" : "own", health: health(w), usageCents: w.usageCents })),
      workerMachines: listed
        .filter((w) => w.readiness?.status === "ready")
        .map((w) => workerMachine({ worker: w.alias, machine: { cpuPercent: w.jobs.length ? 46 : 7, memoryUsedBytes: 5 * GB, memoryTotalBytes: 16 * GB, pressure: "normal" } })),
    },
    terminals: { [checkout.id]: busy.terminals!.j1, ...s.terminals },
  };
});
