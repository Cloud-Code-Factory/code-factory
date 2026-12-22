// The tap's download log (scripts/download-stats.mjs): merging a day's counts into the CSV, then whole runs against a
// throwaway bare repo standing in for GitHub. Nothing here reaches the network.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { fileURLToPath } from "node:url";
import { countsFrom, logDownloads, mergeCounts } from "./download-stats.mjs";

const HEADER = "date,tag,asset,download_count\n";
const release = (tag, assets) => ({
  tag_name: tag,
  assets: Object.entries(assets).map(([name, download_count]) => ({ name, download_count })),
});
/** The API's answer as `gh api --paginate --slurp` prints it: a list of pages. */
const answer = (...releases) => JSON.stringify([releases]);
const merge = (csv, date, ...releases) => mergeCounts(csv, date, countsFrom(answer(...releases)));

test("with no CSV, the first day starts one", () => {
  assert.equal(
    merge(null, "2026-12-22", release("v0.3.2", { "code-factory-0.3.2.zip": 1 })),
    HEADER + "2026-12-22,v0.3.2,code-factory-0.3.2.zip,1\n",
  );
});

test("a new day goes after the earlier ones, its rows sorted by tag and asset", () => {
  const before = HEADER + "2026-12-21,v1,a.zip,5\n";
  assert.equal(
    merge(before, "2026-12-22", release("v2", { "b.zip": 1, "a.zip": 2 }), release("v1", { "a.zip": 3 })),
    before + "2026-12-22,v1,a.zip,3\n2026-12-22,v2,a.zip,2\n2026-12-22,v2,b.zip,1\n",
  );
});

test("a second run on a day replaces that day's rows, even with a lower count", () => {
  const earlier = HEADER + "2026-12-21,v1,a.zip,5\n";
  assert.equal(
    merge(earlier + "2026-12-22,v1,a.zip,7\n", "2026-12-22", release("v1", { "a.zip": 0 })),
    earlier + "2026-12-22,v1,a.zip,0\n",
  );
});

test("earlier rows of a release that is gone stay", () => {
  const before = HEADER + "2026-12-21,v0-gone,a.zip,5\n2026-12-21,v1,a.zip,5\n";
  assert.equal(merge(before, "2026-12-22", release("v1", { "a.zip": 6 })), before + "2026-12-22,v1,a.zip,6\n");
});

test("a release with no assets has no rows", () => {
  assert.equal(
    merge(null, "2026-12-22", release("v2", {}), release("v1", { "a.zip": 6 })),
    HEADER + "2026-12-22,v1,a.zip,6\n",
  );
});

test("every page is read, and a release two pages both carry is logged once", () => {
  const v1 = release("v1", { "a.zip": 1 });
  const pages = JSON.stringify([[release("v2", { "a.zip": 2 }), v1], [v1, release("v0", { "a.zip": 3 })]]);
  assert.equal(
    mergeCounts(null, "2026-12-22", countsFrom(pages)),
    HEADER + "2026-12-22,v0,a.zip,3\n2026-12-22,v1,a.zip,1\n2026-12-22,v2,a.zip,2\n",
  );
});

test("a name with a comma or a quote is quoted, and survives the next day's merge", () => {
  const first = merge(null, "2026-12-21", release('v1,"x"', { "a.zip": 1 }));
  assert.equal(first, HEADER + '2026-12-21,"v1,""x""",a.zip,1\n');
  assert.equal(merge(first, "2026-12-22", release("v2", { "a.zip": 1 })), first + "2026-12-22,v2,a.zip,1\n");
});

const BAD_ANSWERS = {
  "no output": "",
  "not JSON": "<html>",
  "an error object": '{"message":"Not Found"}',
  "an error object as a page": '[{"message":"Not Found"}]',
  "no pages": "[]",
  "no releases": "[[]]",
  "no assets at all": answer(release("v1", {})),
  "a null release": "[[null]]",
  "a release with no tag": '[[{"assets":[]}]]',
  "a release with no assets list": '[[{"tag_name":"v1"}]]',
  "an asset with no name": '[[{"tag_name":"v1","assets":[{"download_count":1}]}]]',
  "a count that isn't a number": answer(release("v1", { "a.zip": "1" })),
  "a negative count": answer(release("v1", { "a.zip": -1 })),
};
for (const [what, text] of Object.entries(BAD_ANSWERS)) {
  test(`an answer with ${what} is refused`, () => assert.throws(() => countsFrom(text), /releases/));
}

test("a log that isn't one is refused, not rewritten", () => {
  const counts = countsFrom(answer(release("v1", { "a.zip": 1 })));
  for (const csv of ["", "date,tag\n", HEADER + "<<<<<<< HEAD\n", HEADER + "2026-12-21,v1,a.zip,\n"]) {
    assert.throws(() => mergeCounts(csv, "2026-12-22", counts), /downloads\.csv/);
  }
});

// Whole runs, against a bare repo as origin.

const temp = mkdtempSync(join(tmpdir(), "download-stats-test."));
after(() => rmSync(temp, { recursive: true, force: true }));
const git = (cwd, ...args) => execFileSync("git", args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });

let n = 0;
/** A bare origin with a source commit on main, and a shallow clone of it, as actions/checkout leaves one. */
function repo() {
  const dir = join(temp, String(n++));
  const origin = join(dir, "origin.git");
  const seed = join(dir, "seed");
  const checkout = join(dir, "checkout");
  mkdirSync(seed, { recursive: true });
  git(dir, "init", "-q", "--bare", "-b", "main", origin);
  git(seed, "init", "-q", "-b", "main");
  writeFileSync(join(seed, "source.txt"), "source\n");
  git(seed, "add", ".");
  git(seed, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "source");
  git(seed, "push", "-q", origin, "main");
  git(dir, "clone", "-q", "--depth=1", `file://${origin}`, checkout);
  return { origin, checkout };
}
const log = (origin) => git(origin, "show", "download-stats:downloads.csv");
const commits = (origin) => Number(git(origin, "rev-list", "--count", "download-stats"));
const quiet = { log() {}, wait: async () => {} };
const at = (day) => () => new Date(`${day}T12:00:00Z`);

test("the first run creates a branch with only the log and a README; later runs add to it", async () => {
  const { origin, checkout } = repo();
  const read = async () => answer(release("v1", { "a.zip": 1 }));
  await logDownloads({ ...quiet, cwd: checkout, read, now: at("2026-12-21") });
  assert.deepEqual(git(origin, "ls-tree", "-r", "--name-only", "download-stats").trim().split("\n"), [
    "README.md",
    "downloads.csv",
  ]);
  assert.equal(commits(origin), 1);

  await logDownloads({ ...quiet, cwd: checkout, read, now: at("2026-12-22") });
  assert.equal(log(origin), HEADER + "2026-12-21,v1,a.zip,1\n2026-12-22,v1,a.zip,1\n");
  assert.equal(commits(origin), 2);
  assert.match(git(origin, "ls-tree", "--name-only", "download-stats"), /README\.md/);
  assert.equal(git(checkout, "status", "--porcelain"), "", "the checkout is left as it was");
});

test("a second run on a day with the same counts succeeds with no commit", async () => {
  const { origin, checkout } = repo();
  const run = (count) =>
    logDownloads({
      ...quiet,
      cwd: checkout,
      read: async () => answer(release("v1", { "a.zip": count })),
      now: at("2026-12-22"),
    });
  await run(1);
  await run(1);
  assert.equal(commits(origin), 1);
  await run(2);
  assert.equal(commits(origin), 2);
  assert.equal(log(origin), HEADER + "2026-12-22,v1,a.zip,2\n");
});

test("the date is the UTC one", async () => {
  const { origin, checkout } = repo();
  const now = () => new Date("2026-12-22T23:30:00-05:00");
  await logDownloads({ ...quiet, cwd: checkout, read: async () => answer(release("v1", { "a.zip": 1 })), now });
  assert.match(log(origin), /^2026-12-23,/m);
});

for (const [when, before] of [
  ["creating the branch", false],
  ["adding to it", true],
]) {
  test(`a run that loses the race while ${when} keeps the winner's rows`, async () => {
    const { origin, checkout } = repo();
    const other = join(checkout, "..", "other");
    git(join(checkout, ".."), "clone", "-q", `file://${origin}`, other);
    const run = (cwd, day, read) => logDownloads({ ...quiet, cwd, read, now: at(day) });
    const counts = (count) => answer(release("v1", { "a.zip": count }));
    if (before) await run(other, "2026-12-20", async () => counts(1));

    let reads = 0;
    await run(checkout, "2026-12-22", async () => {
      // The other run pushes after this one has fetched the branch and before it pushes.
      if (reads++ === 0) await run(other, "2026-12-21", async () => counts(2));
      return counts(3);
    });
    assert.equal(reads, 2, "the counts are read again for the second try");
    assert.equal(
      log(origin),
      HEADER + (before ? "2026-12-20,v1,a.zip,1\n" : "") + "2026-12-21,v1,a.zip,2\n2026-12-22,v1,a.zip,3\n",
    );
    assert.equal(commits(origin), before ? 3 : 2);
  });
}

test("a push that keeps failing fails the run", async () => {
  const { origin, checkout } = repo();
  const hook = join(origin, "hooks", "pre-receive");
  mkdirSync(join(origin, "hooks"), { recursive: true });
  writeFileSync(hook, "#!/bin/sh\necho no pushes today >&2\nexit 1\n");
  chmodSync(hook, 0o755);
  const read = async () => answer(release("v1", { "a.zip": 1 }));
  await assert.rejects(logDownloads({ ...quiet, cwd: checkout, read, now: at("2026-12-22") }), /no pushes today/);
});

test("run as a command, a failed or bad read exits non-zero and leaves the log unchanged", async () => {
  const { origin, checkout } = repo();
  const read = async () => answer(release("v1", { "a.zip": 1 }));
  await logDownloads({ ...quiet, cwd: checkout, read, now: at("2026-12-21") });
  const before = git(origin, "rev-parse", "download-stats");

  const bin = join(checkout, "..", "bin");
  mkdirSync(bin);
  const script = fileURLToPath(new URL("download-stats.mjs", import.meta.url));
  const run = (gh) => {
    writeFileSync(join(bin, "gh"), `#!/bin/sh\n${gh}\n`);
    chmodSync(join(bin, "gh"), 0o755);
    const env = { ...process.env, PATH: bin + delimiter + process.env.PATH };
    return spawnSync(process.execPath, [script], { cwd: checkout, env, encoding: "utf8" });
  };
  // A read can fail after printing whole pages: what it printed must not be logged.
  const failed = run(`echo '${answer(release("v1", { "a.zip": 9 }))}'; echo "HTTP 502" >&2; exit 1`);
  assert.notEqual(failed.status, 0);
  assert.match(failed.stderr, /HTTP 502/);
  for (const bad of ["echo '[[]]'", "echo '<html>'", ":"]) assert.notEqual(run(bad).status, 0, bad);
  assert.equal(git(origin, "rev-parse", "download-stats"), before);

  const good = run(`echo '${answer(release("v1", { "a.zip": 9 }))}'`);
  assert.equal(good.status, 0, good.stderr);
  assert.match(log(origin), /,v1,a\.zip,9\n$/);
});
