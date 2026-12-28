// Says where each issue sits among sub-issues, so implement-issues leaves out the ones a spec builds.
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh issue-place.ts <issue number>...
//
// One line per issue, `#<n> <place>`:
//
//   #12 plain               in no tree (or its parent is closed or in another repo): build it
//   #89 below-spec 18       an open sub-issue of spec #18: /code-factory:implement-spec 18 builds it
//   #20 below-container 7   an open sub-issue of #7, which has specs among its sub-issues: no group builds it
//   #18 spec                has open sub-issues, none with open sub-issues of its own
//   #7 container            has a spec (or another container) among its open sub-issues
//
// A spec is the lowest level with sub-issues; no label says so. This is the rule code-factory's queue reads
// (internal/tracker/places.go), so the dispatcher and this skill agree on which issues a group may hold.
//
// Exits 0 when every issue is plain, 1 when any isn't, 3 when GitHub couldn't be read, 64 on a bad argument.
import { execFileSync } from "node:child_process";

interface Summary {
  total: number;
  completed: number;
}
interface Sub {
  number: number;
  state: string;
  repository: { nameWithOwner: string };
  subIssuesSummary: Summary;
}
interface Node {
  number: number;
  state: string;
  repository: { nameWithOwner: string };
  subIssuesSummary: Summary;
  subIssues: { nodes: Sub[] };
}
/** One issue as the query reads it: its own sub-issues, and its parent's. */
export interface IssueTree extends Node {
  parent: Node | null;
}

export type Place =
  | { kind: "plain" }
  | { kind: "spec" }
  | { kind: "container" }
  | { kind: "below-spec"; of: number }
  | { kind: "below-container"; of: number };

const openSubs = (s: Summary) => s.total - s.completed;
const open = (state: string) => state.toUpperCase() === "OPEN";

const sameRepo = (a: { nameWithOwner: string }, b: { nameWithOwner: string }) =>
  a.nameWithOwner.toLowerCase() === b.nameWithOwner.toLowerCase();

/** Whether an open issue has open sub-issues, and if so whether any of those has open sub-issues of its own. As the
 * queue does, only its sub-issues in its own repo can make it a container; GitHub's count, other repos' sub-issues
 * included, says whether it has any. */
function kindOf(n: Node): "plain" | "spec" | "container" {
  const children = n.subIssues.nodes.filter((c) => open(c.state) && sameRepo(c.repository, n.repository));
  if (openSubs(n.subIssuesSummary) === 0 && children.length === 0) return "plain";
  return children.some((c) => openSubs(c.subIssuesSummary) > 0) ? "container" : "spec";
}

/** placeOf is the issue's Place, by the queue's rule. */
export function placeOf(is: IssueTree): Place {
  const own = kindOf(is);
  if (own !== "plain") return { kind: own };
  const p = is.parent;
  if (!p || !open(p.state) || !sameRepo(p.repository, is.repository)) {
    return { kind: "plain" };
  }
  // p has this open issue below it, so it has sub-issues: a spec, or a container.
  return kindOf(p) === "container" ? { kind: "below-container", of: p.number } : { kind: "below-spec", of: p.number };
}

export function describe(n: number, p: Place): string {
  return "of" in p ? `#${n} ${p.kind} ${p.of}` : `#${n} ${p.kind}`;
}

const node = `number state repository { nameWithOwner } subIssuesSummary { total completed }
  subIssues(first: 100) { nodes { number state repository { nameWithOwner } subIssuesSummary { total completed } } }`;
const query = `query($owner: String!, $name: String!, $n: Int!) {
  repository(owner: $owner, name: $name) { issue(number: $n) { ${node} parent { ${node} } } }
}`;

function read(n: number): IssueTree {
  const out = execFileSync(
    "gh",
    ["api", "graphql", "-f", `query=${query}`, "-F", "owner={owner}", "-F", "name={repo}", "-F", `n=${n}`],
    { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] },
  );
  const issue = JSON.parse(out).data?.repository?.issue as IssueTree | null;
  if (!issue) throw new Error(`no issue #${n}`);
  return issue;
}

function main(args: string[]) {
  const numbers = args.flatMap((a) => a.split(/[\s,]+/)).filter(Boolean).map((a) => Number(a.replace(/^#/, "")));
  if (numbers.length === 0 || numbers.some((n) => !Number.isInteger(n) || n <= 0)) {
    process.stderr.write("usage: issue-place.ts <issue number>...\n");
    process.exit(64);
  }
  let allPlain = true;
  for (const n of numbers) {
    let p: Place;
    try {
      p = placeOf(read(n));
    } catch (e) {
      const err = e as { stderr?: string; message: string };
      process.stderr.write(`Couldn't read #${n}: ${(err.stderr || err.message).trim()}\n`);
      process.exit(3);
    }
    if (p.kind !== "plain") allPlain = false;
    process.stdout.write(describe(n, p) + "\n");
  }
  process.exit(allPlain ? 0 : 1);
}

if (import.meta.main) main(process.argv.slice(2));
