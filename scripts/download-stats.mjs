// Logs the Homebrew tap's download counts for today (UTC) to downloads.csv on this repo's download-stats branch. The
// Download stats workflow (.github/workflows/download-stats.yml) runs it once a day; its header says how to read the log.
//
//   node scripts/download-stats.mjs    in a checkout whose origin it may push to, with gh signed in
//
// It builds the commit with git's plumbing, so the checkout's files, index and branch are left alone. Each try fetches
// the branch, then reads the counts, then pushes without force: a push that lands had the newest log to start from and
// counts newer than any in it, and one that lost a race is refused and tried again from the winner's log.
import { execFile } from "node:child_process";
import { mkdtempSync, realpathSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const TAP = "Cloud-Code-Factory/homebrew-tap";
const BRANCH = "download-stats";
const FILE = "downloads.csv";
const HEADER = "date,tag,asset,download_count";
const TRIES = 5;

const README = `# Download log

\`${FILE}\` has the running download count of each release asset in ${TAP}, one row per day (UTC), tag and asset.
The Download stats workflow on \`main\` (\`.github/workflows/download-stats.yml\`) writes it; its header says how to read
it and what the counts leave out.
`;

/**
 * The counts in the releases API's answer, as `gh api --paginate --slurp` prints it (a JSON list of pages, each a list
 * of releases). Throws unless the whole answer is well formed and has at least one asset.
 */
export function countsFrom(text) {
  const bad = (why) => new Error(`can't use the tap's releases: ${why}`);
  let pages;
  try {
    pages = JSON.parse(text);
  } catch (err) {
    throw bad(err.message);
  }
  if (!Array.isArray(pages) || !pages.every(Array.isArray)) throw bad("the answer isn't a list of pages of releases");
  const isName = (s) => typeof s === "string" && /^[^\r\n]+$/.test(s);
  const counts = [];
  for (const release of pages.flat()) {
    if (!isName(release?.tag_name) || !Array.isArray(release.assets)) throw bad("a release has no tag or assets list");
    for (const asset of release.assets) {
      if (!isName(asset?.name) || !Number.isSafeInteger(asset.download_count) || asset.download_count < 0) {
        throw bad(`an asset of ${release.tag_name} has no name or count`);
      }
      counts.push({ tag: release.tag_name, asset: asset.name, count: asset.download_count });
    }
  }
  if (counts.length === 0) throw bad("they have no assets");
  return counts;
}

const field = (s) => (/[",]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s);
const compare = (a, b) => (a < b ? -1 : a > b ? 1 : 0);

/**
 * The log with date's rows replaced by counts, and every other day's rows as they were. csv is null when there's no log
 * yet; one that isn't a log throws, so a damaged file is never built on.
 */
export function mergeCounts(csv, date, counts) {
  const [header, ...rows] = (csv ?? HEADER).replace(/\n$/, "").split("\n");
  if (header !== HEADER) throw new Error(`${FILE} doesn't start with ${HEADER}`);
  const broken = rows.find((row) => !/^\d{4}-\d{2}-\d{2},.+,.+,\d+$/.test(row));
  if (broken !== undefined) throw new Error(`${FILE} has a line that isn't a row: ${JSON.stringify(broken)}`);

  // Keyed on tag and asset: a release published while the pages are read shows up on two of them.
  const today = new Map(counts.map((c) => [JSON.stringify([c.tag, c.asset]), c]));
  const added = [...today.values()]
    .sort((a, b) => compare(a.tag, b.tag) || compare(a.asset, b.asset))
    .map((c) => `${date},${field(c.tag)},${field(c.asset)},${c.count}`);
  const day = (row) => row.slice(0, date.length);
  const all = [...rows.filter((row) => day(row) !== date), ...added].sort((a, b) => compare(day(a), day(b)));
  return [HEADER, ...all].join("\n") + "\n";
}

/** Runs a command and returns what it printed; input goes to its stdin. A failure's error has its stderr. */
function run(cmd, args, { input = "", ...options } = {}) {
  return new Promise((resolve, reject) => {
    const child = execFile(cmd, args, { maxBuffer: 1 << 28, ...options }, (err, stdout) =>
      err ? reject(err) : resolve(stdout),
    );
    child.stdin.on("error", () => {}); // it exited without reading; its exit code says why
    child.stdin.end(input);
  });
}

const readReleases = () => run("gh", ["api", "--paginate", "--slurp", `repos/${TAP}/releases?per_page=100`]);

/** Logs today's counts to origin's branch. read, now, log and wait are the tests' to replace. */
export async function logDownloads({
  cwd = process.cwd(),
  read = readReleases,
  now = () => new Date(),
  log = console.log,
  wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
} = {}) {
  const temp = mkdtempSync(join(tmpdir(), "download-stats."));
  const bot = { NAME: "github-actions[bot]", EMAIL: "41898282+github-actions[bot]@users.noreply.github.com" };
  const env = {
    ...process.env,
    GIT_INDEX_FILE: join(temp, "index"),
    GIT_AUTHOR_NAME: bot.NAME,
    GIT_AUTHOR_EMAIL: bot.EMAIL,
    GIT_COMMITTER_NAME: bot.NAME,
    GIT_COMMITTER_EMAIL: bot.EMAIL,
  };
  const git = (args, input) => run("git", args, { cwd, env, input });
  const sha = async (args, input) => (await git(args, input)).trim();
  const ref = `refs/heads/${BRANCH}`;

  try {
    for (let attempt = 1; ; attempt++) {
      // ls-remote succeeds with no output when there's no such branch, and fails when origin can't be read.
      let parent = null;
      if (await sha(["ls-remote", "origin", ref])) {
        await git(["fetch", "--quiet", "--no-tags", "origin", ref]);
        parent = await sha(["rev-parse", "FETCH_HEAD"]);
      }
      const hasLog = parent && (await sha(["ls-tree", parent, "--", FILE]));
      const before = hasLog ? await git(["cat-file", "blob", `${parent}:${FILE}`]) : null;

      const counts = countsFrom(await read());
      const date = now().toISOString().slice(0, 10);
      const after = mergeCounts(before, date, counts);
      if (after === before) {
        log(`${date}: nothing changed since the last run`);
        return;
      }

      await git(parent ? ["read-tree", parent] : ["read-tree", "--empty"]);
      const files = parent ? { [FILE]: after } : { [FILE]: after, "README.md": README };
      for (const [path, text] of Object.entries(files)) {
        const blob = await sha(["hash-object", "-w", "--stdin"], text);
        await git(["update-index", "--add", "--cacheinfo", `100644,${blob},${path}`]);
      }
      const tree = await sha(["write-tree"]);
      const commit = await sha(["commit-tree", tree, ...(parent ? ["-p", parent] : []), "-m", `Downloads on ${date}`]);
      try {
        await git(["push", "--quiet", "origin", `${commit}:${ref}`]);
      } catch (err) {
        if (attempt === TRIES) throw err;
        log(`push ${attempt} of ${TRIES} failed, trying again: ${err.message}`);
        await wait(1000 * attempt);
        continue;
      }
      log(`${date}: logged to ${FILE} on ${BRANCH}`);
      return;
    }
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
}

if (process.argv[1] && realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    await logDownloads();
  } catch (err) {
    console.error(err.message);
    process.exitCode = 1;
  }
}
