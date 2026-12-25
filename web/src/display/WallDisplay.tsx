import type { Display, DisplayJob, DisplayWait } from "../generated/server";
import { statusWord } from "../statusWords";
import { type LastAnswer, type Summary, useSummary } from "./useSummary";

// The wall display (GET /display): a page to look at, with nothing to press. It shows one summary at a time, whole:
// the server sends as many rows as fit (internal/server/display.go) and a count of the rest.
export function WallDisplay() {
  return <Screen summary={useSummary()} />;
}

export function Screen({ summary }: { summary: Summary }) {
  switch (summary.kind) {
    case "loading":
      return <Message title="Connecting to the Mac…" />;
    case "no-link":
      return <Message title="Open the display link">Code Factory's console on the Mac shows it, in Settings › Remote access.</Message>;
    case "refused":
      return (
        <Message title="This display link no longer works">
          Open a new one here: Code Factory's console on the Mac shows it, in Settings › Remote access.
        </Message>
      );
    case "away":
      return <Away why={summary.why} last={summary.lastAnswer} now={summary.now} />;
    case "ok":
      return <Now d={summary.data} />;
  }
}

function Message({ title, children }: { title: string; children?: React.ReactNode }) {
  return (
    <main className="message">
      <h1>{title}</h1>
      {children && <p>{children}</p>}
    </main>
  );
}

function Away({ why, last, now }: { why: "unreachable" | "blocked"; last?: LastAnswer; now: number }) {
  return (
    <Message title={why === "blocked" ? "The Mac has blocked this screen for a while" : "Can't reach the Mac"}>
      {why === "blocked" && "Too many wrong tokens came from its address. "}
      {last ? `It last answered at ${clock(last.answeredAt)}, ${ago((now - last.at) / 1000)}.` : "It hasn't answered since this page opened."} Trying again.
    </Message>
  );
}

function Now({ d }: { d: Display }) {
  const [longest, ...others] = d.needsYou;
  return (
    <>
      {longest ? <Takeover d={d} longest={longest} others={others} /> : <Overview d={d} />}
      <Footer d={d} />
    </>
  );
}

// Takeover is Needs you, over everything else: the longest waiting large, the others under it.
function Takeover({ d, longest, others }: { d: Display; longest: DisplayWait; others: DisplayWait[] }) {
  return (
    <main className="takeover">
      <h1>
        Needs you{d.needsYouCount > 1 && <span className="count"> {d.needsYouCount}</span>}
      </h1>
      <section className="longest" aria-label="Waiting longest">
        <p className="where">
          {longest.repo} {refs(longest)}
        </p>
        <p className="title">{longest.title}</p>
        <p className="wait">
          {waitWords[longest.wait]} <span className="for">for {duration(longest.seconds)}</span>
        </p>
      </section>
      {others.length > 0 && (
        <ul aria-label="Also waiting">
          {others.map((w, i) => (
            <li key={i}>
              <span className="title">{w.title}</span>
              <span className="where">
                {w.repo} {refs(w)}
              </span>
              <span className="wait">{waitWords[w.wait]}</span>
            </li>
          ))}
        </ul>
      )}
      <p className="rest">
        {more(d.needsYouCount - d.needsYou.length)}
        <span>{d.runningCount} running</span>
        {d.failedCount > 0 && <span>{d.failedCount} failed</span>}
      </p>
    </main>
  );
}

// waitWords say what kind of wait it is, never what its screen says.
const waitWords: Record<DisplayWait["wait"], string> = {
  permission: "Asks for permission",
  question: "Has a question",
  input: "Waits for your input",
  screen: "Has a prompt or a question on its screen",
  trust: "Asks whether to trust the folder",
  setup: "Claude Code's first-run setup isn't finished",
  merge: "Its pull request waits for your Merge",
  "merge-stuck": "Its merge is stuck",
  stalled: "Stalled",
  "nothing-to-build": "Found nothing to build",
  other: "Waits on you",
};

function Overview({ d }: { d: Display }) {
  const quiet = d.runningCount === 0 && d.failedCount === 0;
  return (
    <main className={quiet ? "overview quiet" : "overview"}>
      {quiet ? (
        <h1 className="all-quiet">All quiet: nothing is running or waiting on you</h1>
      ) : (
        <section aria-labelledby="running">
          <h2 id="running">
            Running now <span className="count">{d.runningCount}</span>
            {more(d.runningCount - d.running.length)}
          </h2>
          {d.running.length > 0 && (
            <ul className="jobs">
              {d.running.map((j, i) => (
                <RunningJob key={i} j={j} />
              ))}
            </ul>
          )}
        </section>
      )}
      {d.failedCount > 0 && (
        <section className="failed" aria-label="Failed">
          <b>{d.failedCount} failed</b>
          <ul>
            {d.failed.map((f, i) => (
              <li key={i}>
                <span className="title">{f.title}</span> <span className="where">{f.repo}</span>
              </li>
            ))}
          </ul>
          {more(d.failedCount - d.failed.length)}
        </section>
      )}
      {(d.upNext.length > 0 || d.autoPaused) && (
        <section aria-labelledby="up-next">
          <h2 id="up-next">
            Up next in each repo {d.autoPaused && <span className="paused">Auto is paused</span>}
            {more(d.upNextCount - d.upNext.length, "repos")}
          </h2>
          {d.upNext.length > 0 && (
            <ul className="next">
              {d.upNext.map((n) => (
                <li key={n.repo}>
                  <span className="auto" data-auto={n.auto}>
                    {{ on: "Auto on", off: "Auto off", paused: "Auto paused" }[n.auto]}
                  </span>
                  <span className="where">{n.repo}</span>
                  <span className="title">
                    {numbers(n.numbers)} {n.title}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
    </main>
  );
}

function RunningJob({ j }: { j: DisplayJob }) {
  return (
    <li>
      <span className="title">{j.title}</span>
      <span className="elapsed">{duration(j.seconds)}</span>
      <span className="where">
        {j.repo} {numbers(j.numbers)} · {j.worker || "the Mac"}
      </span>
      <span className="status" data-unreachable={j.unreachable}>
        {j.unreachable ? "worker unreachable" : statusWord(j.status)}
      </span>
    </li>
  );
}

const windowNames: Record<string, string> = { five_hour: "5 h", seven_day: "7 d" };
const healthWords = { ok: "OK", problem: "problem", checking: "checking", "setting-up": "being set up" };

function Footer({ d }: { d: Display }) {
  return (
    <footer>
      <ul aria-label="Accounts">
        {d.accounts.map((a) => (
          <li key={a.name}>
            <b>{a.name || "Default account"}</b>{" "}
            <span>{a.left.length > 0 ? `${a.left.map((w) => `${windowNames[w.window] ?? w.window} ${w.percent}%`).join(", ")} left` : "usage not known"}</span>
          </li>
        ))}
        {rest(d.accountCount - d.accounts.length)}
      </ul>
      <ul aria-label="Workers">
        {d.workers.map((w) => (
          <li key={w.name} data-health={w.health}>
            <b>{w.name}</b> <span>{healthWords[w.health]}</span>
          </li>
        ))}
        {rest(d.workerCount - d.workers.length)}
        <li className="answered">The Mac answered at {clock(d.answeredAt)}</li>
      </ul>
    </footer>
  );
}

const more = (n: number, what = "") => n > 0 && <span className="more"> +{n} more{what && ` ${what}`}</span>;
const rest = (n: number) => n > 0 && <li className="more">+{n} more</li>;

// refs are what a wait is about: its pull request where it has one, else its spec or issues.
const refs = (w: DisplayWait): string => (w.pullRequest ? `PR #${w.pullRequest}` : numbers(w.numbers));

// numbers are a job's issues, the first two by number.
function numbers(ns: number[]): string {
  const shown = ns.slice(0, 2).map((n) => `#${n}`).join(", ");
  return ns.length > 2 ? `${shown} +${ns.length - 2}` : shown;
}

// clock is the time of day of an RFC 3339 time in its own zone: the Mac's, whatever this device's clock and zone say.
const clock = (at: string): string => at.slice(11, 16);

function duration(seconds: number): string {
  const min = Math.floor(seconds / 60);
  if (min < 1) return "under a minute";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `${h} h ${min % 60} min` : `${Math.floor(h / 24)} d ${h % 24} h`;
}

const ago = (seconds: number): string => (seconds < 60 ? "less than a minute ago" : `${duration(seconds)} ago`);
