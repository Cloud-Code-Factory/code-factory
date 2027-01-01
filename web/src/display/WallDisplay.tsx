import { useEffect } from "react";
import { MachineIcon } from "../MachineIcon";
import { MachineName } from "../MachineName";
import { thisMonth } from "../money";
import type { Display, DisplayFigures, DisplayGraph, DisplayJob, DisplayWait, DisplayWorker } from "../generated/server";
import { ALL_QUIET, AUTO_WORDS, accountName, duration, healthWords, machineUse, percent, timeLeft, usageLeft } from "../sharedWords";
import { statusWord, WORKER_UNREACHABLE } from "../statusWords";
import { useTheme } from "./theme";
import { type LastAnswer, type Summary, useSummary } from "./useSummary";

// The wall display (GET /display): a page to look at, with nothing to press. It shows one summary at a time, whole:
// the server sends as many rows as fit (internal/server/display.go) and a count of the rest.
export function WallDisplay() {
  const summary = useSummary();
  const answer = lastData(summary);
  useTheme(answer?.theme);
  useDimmed(!!answer?.dimmed);
  return <Screen summary={summary} />;
}

// lastData is the Mac's last answer, also while it is slow or can't be reached: how the page looks goes by it.
function lastData(summary: Summary): Display | undefined {
  if (summary.kind === "ok") return summary.data;
  return summary.kind === "away" ? summary.lastAnswer?.data : undefined;
}

// useDimmed marks the page dimmed or not (display.css has its colours), fading from one to the other where the browser
// can.
function useDimmed(dimmed: boolean) {
  useEffect(() => {
    const page = document.documentElement;
    if (page.hasAttribute("data-dimmed") === dimmed) return;
    const set = () => void page.toggleAttribute("data-dimmed", dimmed);
    if (!document.startViewTransition) return set();
    // A fade that is skipped, as on a screen that is off, still changes the page.
    document.startViewTransition(set).ready.catch(() => {});
  }, [dimmed]);
}

export function Screen({ summary }: { summary: Summary }) {
  switch (summary.kind) {
    case "loading":
      return <Message title="Connecting to the Mac…" />;
    case "no-link":
      return <Message title="Open the display link">Code Factory's console on the Mac shows it, in Settings › Wall display.</Message>;
    case "refused":
      return (
        <Message title="This display link no longer works">
          Open a new one here: Code Factory's console on the Mac shows it, in Settings › Wall display.
        </Message>
      );
    case "away":
      return <Away why={summary.why} last={summary.lastAnswer} now={summary.now} />;
    case "ok":
      return <Now d={summary.data} age={summary.age} updating={summary.updating} />;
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
      {last ? `It last answered at ${clock(last.data.answeredAt)}, ${ago((now - last.at) / 1000)}.` : "It hasn't answered since this page opened."} Trying again.
    </Message>
  );
}

// Now is the Mac's last answer, whose age in seconds is given once it is old. That line is over a corner that is empty in
// every layout, or that Running now's finish leaves free (display.css), so it takes no row from the rest.
function Now({ d, age, updating }: { d: Display; age?: number; updating?: boolean }) {
  const [longest, ...others] = d.needsYou;
  return (
    <>
      {age !== undefined && (
        <p className="slow" data-updating={updating || undefined}>
          {updating ? `Code Factory was updated: loading its new page. Last updated ${ago(age)}.` : `The Mac is slow to answer. Last updated ${age}s ago.`}
        </p>
      )}
      {longest ? <Takeover d={d} longest={longest} others={others} /> : <Work d={d} />}
      <Footer d={d} takeover={!!longest} />
    </>
  );
}

// Takeover is Needs you, over everything but the footer: the longest waiting large, the others under it.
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
        <span>
          {d.runningCount} running
          {d.runningCount > 0 && d.finish && <>, <Finish at={d.finish} now={d.answeredAt} /></>}
        </span>
        {d.failedCount > 0 && <span>{d.failedCount} failed</span>}
        <Mac d={d} />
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

// Work is what is running, failed and up next, shown while nothing needs you.
function Work({ d }: { d: Display }) {
  const quiet = d.runningCount === 0 && d.failedCount === 0;
  return (
    <main className={quiet ? "work quiet" : "work"}>
      {quiet ? (
        <h1 className="all-quiet">{ALL_QUIET}</h1>
      ) : (
        <section aria-labelledby="running">
          <h2 id="running">
            Running now <span className="count">{d.runningCount}</span>
            {more(d.runningCount - d.running.length)}
            {d.runningCount > 0 && d.finish && <> <Finish at={d.finish} now={d.answeredAt} /></>}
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
                    {AUTO_WORDS[n.auto]}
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

// Finish is when all repos should finish, and the time left until then as the Mac answered.
function Finish({ at, now }: { at: string; now: string }) {
  const today = at.slice(0, 10) === now.slice(0, 10);
  return (
    <span className="finish">
      done ~{!today && `${day(at)}, `}
      {clock(at)} (in {timeLeft(new Date(at), new Date(now))})
    </span>
  );
}

function RunningJob({ j }: { j: DisplayJob }) {
  return (
    <li>
      <span className="title">
        <MachineIcon worker={j.worker} kind={j.workerKind} />
        {j.title}
      </span>
      <span className="elapsed">{duration(j.seconds)}</span>
      <span className="where">
        {j.repo} {numbers(j.numbers)} · {j.worker || "the Mac"}
      </span>
      <span className="status" data-unreachable={j.unreachable}>
        {j.unreachable ? WORKER_UNREACHABLE : statusWord(j.status)}
      </span>
    </li>
  );
}

// Footer has a row less in a takeover, whose own last line has the Mac. The worker this display is on is named once: by
// its graphs, or on the workers line when it has none.
function Footer({ d, takeover }: { d: Display; takeover: boolean }) {
  const own = d.workers.find((w) => w.name === d.graph?.worker);
  const others = d.workers.filter((w) => w !== own);
  const unshown = d.workerCount - d.workers.length;
  return (
    <footer>
      {own && d.graph && <Graph graph={d.graph} worker={own} />}
      <ul aria-label="Accounts">
        {d.accounts.map((a) => (
          <li key={a.name}>
            <b>{accountName(a.name)}</b>{" "}
            <span>{usageLeft(a.left)}</span>
          </li>
        ))}
        {rest(d.accountCount - d.accounts.length)}
      </ul>
      {(others.length > 0 || unshown > 0) && (
        <ul aria-label="Workers">
          {others.map((w) => (
            <li key={w.name} data-health={w.health}>
              <Health w={w} />
              {w.figures && (
                <>
                  {" "}
                  <Figures f={w.figures} />
                </>
              )}
              <Usage w={w} />
            </li>
          ))}
          {rest(unshown)}
        </ul>
      )}
      {!takeover && (
        <p>
          <Mac d={d} />
        </p>
      )}
    </footer>
  );
}

// Health is a worker's name behind its dot and icon, and a word for how it is unless it's OK: then the dot alone says so.
function Health({ w }: { w: DisplayWorker }) {
  return (
    <>
      <b>
        <MachineName worker={w.name} kind={w.kind} health={w.health} />
      </b>
      {w.health !== "ok" && (
        <>
          {" "}
          <span className="health">{healthWords[w.health]}</span>
        </>
      )}
    </>
  );
}

// Mac is the Mac with a green dot, as it answers, its icon and its own figures, where it has any. The dot is grey while it is
// slow to answer (display.css), and never red: when the Mac can't be reached, Away has the whole screen.
function Mac({ d }: { d: Display }) {
  return (
    <span className="mac">
      <b>
        <MachineName />
      </b>
      {d.mac && (
        <>
          {" "}
          <Figures f={d.mac} />
        </>
      )}
    </span>
  );
}

// Figures are a machine's CPU and memory now, amber or red as the server's level says.
function Figures({ f }: { f: DisplayFigures }) {
  return (
    <span className="figures" data-level={f.level}>
      {machineUse(f.cpu, f.memory)}
    </span>
  );
}

// Usage is what a cloud worker has used this month, however it is; nothing for any other, or while it isn't known.
function Usage({ w }: { w: DisplayWorker }) {
  if (w.usageCents === undefined) return null;
  return (
    <>
      {" "}
      <span className="usage">{thisMonth(w.usageCents)}</span>
    </>
  );
}

// Graph is the last half hour of the worker this display is on, how it is, its figures now (none: they aren't known), and
// its usage.
function Graph({ graph, worker }: { graph: DisplayGraph; worker: DisplayWorker }) {
  const now = worker.figures;
  return (
    <section className="graph" data-health={worker.health} aria-label={`${worker.name}, the last 30 minutes`}>
      <Health w={worker} />
      <Use what="CPU" now={now?.cpu} level={now?.level} points={graph.cpu} />
      <Use what="Memory" now={now?.memory} level={now?.level} points={graph.memory} />
      <Usage w={worker} />
    </section>
  );
}

function Use({ what, now, level, points }: { what: string; now?: number; level?: string; points: (number | null)[] }) {
  return (
    <>
      <span className="figures" data-level={level}>
        {what} {percent(now)}
      </span>
      <Sparkline name={`${what} ${now === undefined ? "not known now" : percent(now)}`} points={points} />
    </>
  );
}

// Sparkline draws the points on a fixed 0 to 100% scale, broken where there is none; nothing with fewer than two.
function Sparkline({ name, points }: { name: string; points: (number | null)[] }) {
  if (points.filter((p) => p !== null).length < 2) return null;
  const d = points
    .map((p, i) => {
      if (p === null) return "";
      if (i > 0 && points[i - 1] !== null) return `L${i} ${100 - p}`;
      const alone = (points[i + 1] ?? null) === null; // a dot, as a line's round ends draw one of no length
      return `M${i} ${100 - p}${alone ? "h0" : ""}`;
    })
    .join("");
  return (
    <svg role="img" aria-label={name} viewBox={`0 0 ${points.length - 1} 100`} preserveAspectRatio="none">
      <path d={d} />
    </svg>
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

// clock is the time of day of an RFC 3339 time in its own zone, "3:04 PM": the Mac's, whatever this device's clock, zone and
// language say.
function clock(at: string): string {
  const hour = Number(at.slice(11, 13));
  return `${hour % 12 || 12}:${at.slice(14, 16)} ${hour < 12 ? "AM" : "PM"}`;
}

// day is the date of an RFC 3339 time in its own zone, "Dec 23".
const day = (at: string): string => new Date(at.slice(0, 10)).toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" });

const ago = (seconds: number): string => (seconds < 60 ? "less than a minute ago" : `${duration(seconds)} ago`);
