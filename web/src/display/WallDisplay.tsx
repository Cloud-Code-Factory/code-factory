import type { Display, DisplayFigures, DisplayGraph, DisplayJob, DisplayWait } from "../generated/server";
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
      <Footer d={d} takeover={!!longest} />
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

// Footer has a row less in a takeover, whose own last line has the Mac: the takeover keeps the room.
function Footer({ d, takeover }: { d: Display; takeover: boolean }) {
  const graph = takeover ? undefined : d.graph;
  return (
    <footer>
      {graph && <Graph graph={graph} now={d.workers.find((w) => w.name === graph.worker)?.figures} />}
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
            {w.figures && w.name !== graph?.worker && (
              <>
                {" "}
                <Figures f={w.figures} />
              </>
            )}
          </li>
        ))}
        {rest(d.workerCount - d.workers.length)}
      </ul>
      {!takeover && (
        <p>
          <Mac d={d} />
        </p>
      )}
    </footer>
  );
}

// Mac is the Mac's own figures, where it has any, and when it answered.
function Mac({ d }: { d: Display }) {
  return (
    <>
      {d.mac && (
        <span className="mac">
          <b>The Mac</b> <Figures f={d.mac} />
        </span>
      )}
      <span className="answered">The Mac answered at {clock(d.answeredAt)}</span>
    </>
  );
}

// percent is a figure, or a placeholder (not 0%) while it isn't known.
const percent = (n?: number): string => (n === undefined ? "–" : `${n}%`);

// Figures are a machine's CPU and memory now, amber or red as the server's level says.
function Figures({ f }: { f: DisplayFigures }) {
  return (
    <span className="figures" data-level={f.level}>
      {`CPU ${percent(f.cpu)} mem ${percent(f.memory)}`}
    </span>
  );
}

// Graph is the last half hour of the worker this display is on, and its figures now (none: they aren't known).
function Graph({ graph, now }: { graph: DisplayGraph; now?: DisplayFigures }) {
  return (
    <section className="graph" aria-label={`${graph.worker}, the last 30 minutes`}>
      <b>{graph.worker}</b>
      <Use what="CPU" now={now?.cpu} level={now?.level} points={graph.cpu} />
      <Use what="Memory" now={now?.memory} level={now?.level} points={graph.memory} />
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
