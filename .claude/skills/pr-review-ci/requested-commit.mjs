// Settles which commit a Claude review runs on, from the `@claude review` comment that asked for it.
//
//   COMMENT=<the comment's body> node requested-commit.mjs <pull request number>
//
// A step of the Review job (.github/workflows/claude-review.yml) runs this from a checkout of the default branch, before
// any file of the pull request is on the runner. Everything after it reviews the commit it writes to $GITHUB_OUTPUT, so
// a push meanwhile changes nothing:
//
//   commit=<sha>       the commit to review, in full
//   merge_base=<sha>   where it left the base branch: the review's diff starts there
//
// The comment is data: at most one word of it is looked up, and only hex digits of that reach GitHub's API.
//   @claude review <commit>      that commit, once GitHub says it is in the head's history and not in the base branch's.
//                                A short one (7 or more characters) must match one of the pull request's commits.
//   @claude review [other words] the head as it is now, only when the head is in the repo itself.
// What looks like a commit but isn't one of the pull request's (a typo, one force-pushed away, the base branch's, another
// pull request's) is refused, never reviewed at the head. A refusal, or a failed read, prints one notice for the run and
// exits 1: the job ends there, having posted nothing, and the merge gate reports the review as missing.
// Tests: plugin/tests/requested-commit.test.mjs.
import { appendFileSync } from "node:fs";
import { gh, whyUnread } from "../../../plugin/scripts/issue-context.ts";

const REPO = "repos/{owner}/{repo}";
const FULL = /^[0-9a-f]{40}$/;
/** GitHub lists no more of a pull request's commits than this. */
const LISTED = 250;

/** Why there is no review. Anything else thrown is a read that failed. */
class Refused extends Error {}
const refuse = (why) => {
  throw new Refused(why);
};

const [pr] = process.argv.slice(2);
if (!/^[1-9]\d*$/.test(pr ?? "") || process.env.COMMENT === undefined || !process.env.GITHUB_OUTPUT) {
  process.stderr.write("usage: COMMENT=<body> GITHUB_OUTPUT=<file> requested-commit.mjs <pull request number>\n");
  process.exit(64);
}
try {
  const { commit, mergeBase } = settle(process.env.COMMENT);
  appendFileSync(process.env.GITHUB_OUTPUT, `commit=${commit}\nmerge_base=${mergeBase}\n`);
} catch (error) {
  const why = error instanceof Refused ? error.message : `The commit to review couldn't be checked: ${whyUnread(error)}`;
  // One line, with % escaped, as a workflow command takes it.
  process.stdout.write(`::notice title=No Claude review::${why.replace(/\s+/g, " ").trim().replaceAll("%", "%25")}\n`);
  process.exitCode = 1;
}

function settle(comment) {
  const named = namedCommit(comment);
  const pull = read(
    `pulls/${pr}`,
    "{head: .head.sha, headRepo: .head.repo.id, baseRepo: .base.repo.id, base: .base.ref, baseSha: .base.sha, merged, commits}",
  );
  // A deleted head repository has no id.
  if (named === undefined && (pull.headRepo ?? null) !== pull.baseRepo) {
    refuse("This pull request is from another repository, so name the commit you read: @claude review <commit>.");
  }
  const commit = named === undefined ? pull.head : named.length === 40 ? named : lengthen(named, pull);
  for (const sha of [commit, pull.head]) if (!FULL.test(sha)) throw new Error("GitHub gave no commit");

  const notIts = () => refuse(`${commit} isn't one of this pull request's commits as it is now: check the commit and ask again.`);
  // By history, not by the pull request's list of commits, which stops at LISTED.
  if (named !== undefined && !["ahead", "identical"].includes(compare(commit, pull.head, notIts).status)) notIts();
  // A merged pull request's commits are all in its base branch by now.
  const base = pull.merged ? pull.baseSha : encodeURIComponent(`refs/heads/${pull.base}`);
  const own = compare(base, commit);
  if (own.ahead_by === 0) notIts();
  if (!FULL.test(own.merge_base)) throw new Error("GitHub gave no merge base");
  return { commit, mergeBase: own.merge_base };
}

/** The commit the comment names, in lower case, or undefined when it names none. */
function namedCommit(comment) {
  const said = comment.trim().replace(/^@claude\s+review/i, "");
  const word = (said.trim().split(/\s+/)[0] ?? "").replace(/^[^0-9a-z]+|[^0-9a-z]+$/gi, "").toLowerCase();
  if (/^[0-9a-f]{7,40}$/.test(word)) return word;
  // Digits alone, this short, are an issue's number or a year.
  if (/^(?=.*\d)(?=.*[a-f])[0-9a-f]{4,6}$/.test(word)) refuse(`${word} is too short for a commit: give at least 7 characters of it.`);
  // Letters and digits run together, as in a commit with a wrong character or too many.
  if (/^(?=.*\d)[0-9a-z]{7,}$/.test(word)) refuse(`${word} isn't a commit: check it and ask again.`);
  // One in a link, a range or later in the same line was meant as the commit, or may have been.
  const line = said.split(/[\r\n]/)[0];
  if (/(?<![0-9a-z])(?=[a-f]*\d)(?=\d*[a-f])[0-9a-f]{7,40}(?![0-9a-z])/i.test(line)) {
    refuse("The request has a commit in it, but not right after `@claude review`: write @claude review <commit>.");
  }
  return undefined;
}

/** The one commit of the pull request's that starts with `short`. */
function lengthen(short, pull) {
  if (pull.commits > LISTED) {
    refuse(`This pull request has more than ${LISTED} commits, too many to look ${short} up in: give the full 40-character commit.`);
  }
  const all = gh(["api", `${REPO}/pulls/${pr}/commits?per_page=100`, "--paginate", "--jq", ".[].sha"]).split("\n");
  const matches = all.filter((sha) => sha.startsWith(short));
  if (matches.length > 1) refuse(`${short} is the start of more than one of this pull request's commits: give more of it.`);
  if (matches.length === 0) refuse(`${short} isn't one of this pull request's commits as it is now: check the commit and ask again.`);
  return matches[0];
}

/** How `to` stands to `from`: its status, how many commits it has that `from` doesn't, and where they parted. */
function compare(from, to, unknown) {
  try {
    return read(`compare/${from}...${to}?per_page=1`, "{status, ahead_by, merge_base: .merge_base_commit.sha}");
  } catch (error) {
    if (unknown !== undefined && /\(HTTP 404\)/.test(whyUnread(error))) unknown();
    throw error;
  }
}

function read(path, jq) {
  return JSON.parse(gh(["api", `${REPO}/${path}`, "--jq", jq]));
}
