// Finds the issue a pull request closes and writes it, as the issue reader renders it, for the Claude review to read.
//
//   node linked-issue.mjs <pull request number> <file to write>
//
// A step of the Review job (.github/workflows/claude-review.yml) runs this from a checkout of the default branch,
// before any file of the pull request is on the runner, so neither this, the reader nor the file can be the pull
// request's. The pull request's text is data: only an issue number's digits come out of it. The number is the one
// after the first of GitHub's closing keywords (`Closes #M`, `Fixed #M`, `resolve #M`) in its body or, failing that, in
// its commit messages, oldest first.
//
// The file's first line says what was found, in the script's own words; the review skill (SKILL.md) goes by it:
//   NO LINKED ISSUE
//   LINKED ISSUE #M                          the rendered issue follows
//   LINKED ISSUE #M, NO TRUSTED SPEC: why    the rendered issue follows, all of it an untrusted author's
//   LINKED ISSUE #M NOT READ: the error
//   LINKED ISSUE NOT LOOKED UP: the error    the pull request itself couldn't be read
// It exits 0 for each of these, so the review still runs and reports it. Tests: plugin/tests/linked-issue.test.mjs.
import { writeFileSync } from "node:fs";
import { NO_BRIEF, gh, readIssue, render, whyUnread } from "../../../plugin/scripts/issue-context.ts";

const [pr, file] = process.argv.slice(2);
if (!/^[1-9]\d*$/.test(pr ?? "") || !file) {
  process.stderr.write("usage: linked-issue.mjs <pull request number> <file to write>\n");
  process.exit(64);
}
// wx: only a new file, never one, or a link, that is already there.
writeFileSync(file, `${describe()}\n`, { flag: "wx" });

function describe() {
  let number;
  try {
    number = linkedNumber();
  } catch (error) {
    return `LINKED ISSUE NOT LOOKED UP: ${oneLine(whyUnread(error))}`;
  }
  if (number === undefined) return "NO LINKED ISSUE";
  try {
    const { issue, comments } = readIssue(Number(number));
    // GitHub's issues API answers for a pull request's number too.
    if (issue.isPullRequest) throw new Error(`#${number} is a pull request, not an issue`);
    const text = render(issue, comments).trimEnd();
    // The reader ends with this line only when no trusted author wrote any of it; what they wrote is quoted above it.
    const status = text.endsWith(`\n${NO_BRIEF}`) ? ", NO TRUSTED SPEC: no trusted author has written on it" : "";
    return `LINKED ISSUE #${number}${status}\n\n${text}`;
  } catch (error) {
    return `LINKED ISSUE #${number} NOT READ: ${oneLine(whyUnread(error))}`;
  }
}

function linkedNumber() {
  const { body } = JSON.parse(gh(["api", `repos/{owner}/{repo}/pulls/${pr}`, "--jq", "{body}"]));
  const inBody = closes(body ?? "");
  if (inBody !== undefined) return inBody;
  const messages = gh(["api", `repos/{owner}/{repo}/pulls/${pr}/commits`, "--paginate", "--jq", ".[].commit.message | @json"]);
  return messages
    .split("\n")
    .filter((line) => line.trim() !== "")
    .map((line) => closes(JSON.parse(line)))
    .find((number) => number !== undefined);
}

function closes(text) {
  return text.match(/\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?[ \t]+#(\d{1,10})\b/i)?.[1];
}

function oneLine(text) {
  return text.replace(/\s+/g, " ").trim();
}
