// What the Claude review may do, as one function: refusal(call, { root, pr, issueFile, commit }) returns why a tool call
// is refused, or null. Everything is a list of what's allowed; what isn't on a list is refused. guard.mjs runs it. The
// rules in prose: docs/agents/claude-review.md. Tests: plugin/tests/review-guard.test.mjs.
import { lstatSync, realpathSync } from "node:fs";
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

/** Why a call is refused. Anything else thrown is a fault, which guard.mjs refuses too. */
class Refused extends Error {}
const refuse = (why) => {
  throw new Refused(why);
};

export function refusal(call, { root, pr, issueFile, commit }) {
  try {
    const { tool_name: tool, tool_input: input, cwd } = call;
    if (typeof tool !== "string" || typeof input !== "object" || input === null) refuse("it isn't a tool call");
    if (typeof cwd !== "string") refuse("it doesn't say which directory it runs in");
    if (!Object.hasOwn(TOOLS, tool)) refuse(`the review doesn't use the ${tool} tool`);
    TOOLS[tool](input, { root, pr, issueFile, commit, cwd });
    return null;
  } catch (error) {
    if (error instanceof Refused) return error.message;
    throw error;
  }
}

// ---- Tools

const free = () => {};
const TOOLS = {
  Bash: ({ command }, at) => checkCommand(command, at),
  // The linked issue is the one file outside the checkout the review reads, by its exact path.
  Read: ({ file_path }, at) => {
    if (file_path !== at.issueFile) checkToolPath(file_path, at);
  },
  NotebookRead: ({ notebook_path }, at) => checkToolPath(notebook_path, at),
  LS: ({ path }, at) => checkToolPath(path, at),
  Glob: ({ pattern, path }, at) => {
    checkToolPath(path ?? ".", at);
    checkGlob(pattern, { ...at, cwd: resolve(at.cwd, path ?? ".") });
  },
  Grep: ({ path, glob }, at) => {
    checkToolPath(path ?? ".", at);
    if (glob !== undefined) checkGrepGlob(glob);
  },
  // By exact name: a pull request can carry skills of its own in a subfolder's .claude/, listed as `folder:name`.
  Skill: ({ skill }) => {
    if (skill !== "code-review" && skill !== "pr-review-ci") refuse("the review uses only the code-review skill");
  },
  Agent: checkAgent,
  Task: checkAgent,
  // These read no file and run no command.
  ReportFindings: free,
  SendMessage: free,
  StructuredOutput: free,
  SubagentHandback: free,
  TaskCreate: free,
  TaskGet: free,
  TaskList: free,
  TaskStop: free,
  TaskUpdate: free,
  TodoWrite: free,
  ToolSearch: free,
  WaitForMcpServers: free,
  // The action's server takes the pull request's number from the event, not from the call. Without a commit it would
  // comment on the newest head, whose lines may not be the ones reviewed.
  mcp__github_inline_comment__create_inline_comment: ({ commit_id }, { commit }) => {
    if (commit_id !== commit) refuse(`comment on the commit under review: commit_id ${commit}`);
  },
};

function checkAgent({ isolation, cwd }) {
  if (isolation !== undefined || cwd !== undefined) refuse("a subagent works in the checkout itself");
}

// ---- Paths

/** Refuses a path that leads out of the checkout, links followed, or into .git, which holds the job's credential. */
function checkPath(path, { root, cwd }) {
  const outside = () => refuse(`${JSON.stringify(path)} is outside the checkout, or can't be told to be inside it`);
  if (path.startsWith("~") || path.split(/[/\\]/).includes("..")) outside();
  // A path isn't there yet when its last parts don't exist: follow the links of the part that does.
  let existing = resolve(cwd, path);
  let missing = "";
  let real;
  while (real === undefined) {
    try {
      real = realpathSync(existing);
    } catch (error) {
      if (!["ENOENT", "ENOTDIR", "ENAMETOOLONG"].includes(error.code) || dirname(existing) === existing) outside();
      // A link whose target isn't there now could lead anywhere by the time the call reads it.
      if (error.code !== "ENAMETOOLONG" && lstatSync(existing, { throwIfNoEntry: false })?.isSymbolicLink()) outside();
      missing = join(basename(existing), missing);
      existing = dirname(existing);
    }
  }
  const inside = relative(root, join(real, missing));
  const [first] = inside.split(sep);
  if (first === ".." || isAbsolute(inside)) outside();
  if (first.toLowerCase() === ".git") refuse(`${JSON.stringify(path)} is git's own data, not a file of the checkout`);
}

/** A file tool's path. Claude Code trims it and expands `~` itself, so one that needs either is refused. */
function checkToolPath(path, at) {
  if (typeof path !== "string" || path === "" || path !== path.trim() || /[\0-\x1f]/.test(path)) {
    refuse("it doesn't name a plain path");
  }
  checkPath(path, at);
}

/** The Glob tool's pattern: the folder it starts from is the part before its first wildcard. */
function checkGlob(pattern, at) {
  checkToolPath(pattern, at);
  if (pattern.includes("..") || /[{,][/~]/.test(pattern)) refuse("a glob can't contain .. or, in braces, a path from /");
  const parts = pattern.split("/");
  const wild = parts.findIndex((part) => /[*?[\]{}()!\\]/.test(part));
  checkPath(parts.slice(0, wild < 0 ? parts.length : wild).join("/") || (isAbsolute(pattern) ? "/" : "."), at);
}

/**
 * The Grep tool's glob filter. Grep leaves .git out with a glob of its own, but ripgrep's last matching glob wins, so
 * a filter that matches the name .git could bring it back.
 */
function checkGrepGlob(glob) {
  if (typeof glob !== "string" || /[\\\0-\x1f]/.test(glob) || glob.includes("..")) refuse("it isn't a plain glob");
  for (const one of glob.split(/[\s,]+(?![^{]*\})/).filter(Boolean)) {
    if (one.startsWith("!")) continue;
    for (const alternative of expandBraces(one)) {
      const parts = alternative.split("/").filter((part) => part !== "" && part !== "**");
      if (parts.length === 0 || couldNameGit(parts[0])) {
        refuse(`the glob ${JSON.stringify(one)} could match .git: name a file type or a folder, such as *.ts or web/**`);
      }
    }
  }
}

function expandBraces(glob) {
  const group = glob.match(/^([^{}]*)\{([^{}]*)\}(.*)$/s);
  if (!group) return /[{}]/.test(glob) ? refuse("braces inside braces aren't allowed in a glob") : [glob];
  return group[2].split(",").flatMap((option) => expandBraces(group[1] + option + group[3]));
}

function couldNameGit(part) {
  const pattern = part
    .replace(/\[.*\]/g, "*")
    .replace(/[.+^$()|[\]]/g, "\\$&")
    .replace(/\*+/g, ".*")
    .replace(/\?/g, ".");
  return new RegExp(`^${pattern}$`, "i").test(".git");
}

// ---- Shell commands

function checkCommand(command, at) {
  if (typeof command !== "string") refuse("it has no command");
  // Relative paths are checked against the root, and git in a folder the pull request made could read a config of its own.
  if (at.cwd !== at.root && !sameDirectory(at.cwd, at.root)) refuse(`commands run from the checkout's root, ${at.root}`);
  for (const { words, heredoc } of parse(command)) {
    const [name, ...args] = words;
    if (!Object.hasOwn(COMMANDS, name)) refuse(`the review doesn't run ${JSON.stringify(name)}; ${WHAT_RUNS}`);
    if (heredoc && !(name === "gh" && args[0] === "pr" && args[1] === "comment")) refuse("only the summary comment takes a heredoc");
    COMMANDS[name](args, { ...at, heredoc });
  }
}

const WHAT_RUNS =
  "it runs git diff, log, show, blame, status, rev-parse, merge-base and ls-files, gh pr view and comment on its " +
  "own pull request, and cat, head, tail, sed -n, grep, ls, wc, sort, uniq, cut, nl, tr and echo";

function sameDirectory(a, b) {
  try {
    return realpathSync(a) === b;
  } catch {
    return false;
  }
}

/**
 * Splits a command line into plain commands the way bash does, and refuses what would make bash run something other
 * than the words as written: substitution, variables, unquoted globs and braces, redirects to a file, background jobs.
 */
function parse(text) {
  if (text.includes("\0")) refuse("it contains a null byte");
  const commands = [];
  let words = [];
  let word = null; // the current word's text
  let bare = ""; // the same word with every quoted character as `_`, to tell what the shell would expand
  const add = (chars, unquoted) => {
    word = (word ?? "") + chars;
    bare += unquoted ? chars : "_".repeat(chars.length);
  };
  const endWord = () => {
    if (word === null) return;
    // grep's own filters keep their prefix whatever the shell expands them to, so they stay options.
    if (/[*?[]/.test(bare) && !/^--(include|exclude)=[^/]*$/.test(bare)) refuse("quote a pattern, or name the files: the shell would expand it");
    // Whatever is between them, more braces too: bash expands {{a},b} and {a{b},c}.
    if (/\{.*(,|\.\.).*\}/s.test(bare)) refuse("the shell would expand the braces: quote them, or write each word");
    if (/(^|[=:])~/.test(bare)) refuse("the shell would expand ~");
    if (bare.startsWith("#")) refuse("leave comments out of the command");
    words.push(word);
    word = null;
    bare = "";
  };
  const endCommand = (heredoc) => {
    endWord();
    if (words.length > 0) commands.push({ words, heredoc: heredoc === true });
    words = [];
  };

  let i = 0;
  while (i < text.length) {
    const c = text[i];
    const rest = text.slice(i);
    let m;
    if (c === "'") {
      const end = text.indexOf("'", i + 1);
      if (end < 0) refuse("a quote isn't closed");
      add(text.slice(i + 1, end), false);
      i = end + 1;
    } else if (c === '"') {
      // A backslash before anything but $ ` " \ or a newline stays in the word.
      m = rest.match(/^"((?:[^"\\$`]|\\[\s\S])*)"/);
      if (!m) refuse("use single quotes: this double-quoted text isn't closed, or has a $ or ` the shell would expand");
      add(m[1].replace(/\\([$`"\\\n])/g, (_, escaped) => (escaped === "\n" ? "" : escaped)), false);
      i += m[0].length;
    } else if (c === "\\") {
      if (i + 1 >= text.length) refuse("it ends in a backslash");
      if (text[i + 1] !== "\n") add(text[i + 1], false);
      i += 2;
    } else if (c === " " || c === "\t") {
      endWord();
      i += 1;
    } else if ((m = rest.match(/^(\n|;|&&|\|\|?(?!&))/))) {
      endCommand();
      i += m[0].length;
    } else if ((m = rest.match(/^<<[ \t]*(?:'(\w+)'|"(\w+)")[ \t]*\n/))) {
      const lines = text.slice(i + m[0].length).split("\n");
      const end = lines.indexOf(m[1] ?? m[2]);
      if (end < 0) refuse("the heredoc has no end");
      if (lines.slice(end + 1).some((line) => line.trim() !== "")) refuse("nothing may follow the heredoc");
      endCommand(true);
      i = text.length;
    } else if ((m = rest.match(/^>(?:&[12]|>?[ \t]*\/dev\/null)(?=[\s;|&]|$)/)) && (word === null || /^[12]$/.test(bare))) {
      word = null;
      bare = "";
      i += m[0].length;
    } else if ("<>&()$`".includes(c)) {
      refuse(
        `the review runs plain commands, with no ${c} outside single quotes: no redirect (but to /dev/null), ` +
          "substitution, variable or background job, and a comment's heredoc has a quoted delimiter and nothing after it",
      );
    } else {
      add(c, true);
      i += 1;
    }
  }
  endCommand();
  if (commands.length === 0) refuse("it has no command");
  return commands;
}

// ---- The commands

/** `args` are options that `options` matches in full, or paths and revisions that don't lead out of the checkout. */
function checkArgs(name, args, options, at) {
  let ended = false;
  for (const arg of args) {
    if (arg === "--") {
      ended = true; // Or maybe not: `-S --` takes it as a value and options go on, so an option is no more allowed after it.
    } else if (arg.startsWith("-")) {
      // After `--` it's a file, which can be a link out of the checkout that the pull request named like an option.
      if (ended) refuse(`put options before --, and write a file whose name starts with - as ./${arg}`);
      if (!options.test(arg)) refuse(`the review doesn't run ${name} with ${JSON.stringify(arg)}`);
    } else {
      checkPath(arg, at);
    }
  }
}

/** Matches one whole option: the long names (each with or without `=value`), or one of the short forms. */
const options = (long, ...short) =>
  new RegExp(`^(?:--(?:${long.trim().split(/\s+/).join("|")})(?:=[\\s\\S]*)?${short.map((s) => `|${s}`).join("")})$`);

// Long names in full, since git also takes any unambiguous start of one. Left out on purpose: --output, --no-index,
// --ext-diff, --textconv, --contents, --ignore-revs-file, --show-signature and blame's -S, which write a file, read one
// outside the repo's history or start a program.
const DIFF = `abbrev cached cc check color color-words compact-summary cumulative diff-algorithm diff-filter dirstat
  exit-code find-copies find-copies-harder find-renames full-index function-context histogram ignore-all-space
  ignore-blank-lines ignore-cr-at-eol ignore-space-at-eol ignore-space-change inter-hunk-context merge-base minimal
  name-only name-status no-color no-ext-diff no-patch no-prefix no-renames no-textconv numstat patch patch-with-stat
  patience pickaxe-all pickaxe-regex quiet raw relative shortstat staged stat summary text unified word-diff
  word-diff-regex`;
const DIFF_SHORT = ["-[pusRwbWzaqc]+", "-U\\d+", "-[MCBl]\\d*%?", "-[SG][\\s\\S]*"];
const LOG = `${DIFF} abbrev-commit after all ancestry-path author before branches cherry-pick committer date decorate
  extended-regexp first-parent fixed-strings follow format graph grep invert-grep left-right max-count merges
  no-abbrev-commit no-decorate no-merges no-walk oneline perl-regexp pretty regexp-ignore-case remotes reverse since
  skip tags topo-order until`;
const LOG_SHORT = [...DIFF_SHORT, "-\\d+", "-n\\d*", "-L[\\s\\S]*", "-[miEFPt]+"];
const GIT = {
  diff: options(DIFF, ...DIFF_SHORT),
  log: options(LOG, ...LOG_SHORT),
  show: options(LOG, ...LOG_SHORT),
  blame: options(
    "abbrev date first-parent line-porcelain porcelain root show-email show-name show-number since",
    "-[wpeslftnc]+",
    "-L[\\s\\S]*",
    "-[MC]\\d*",
  ),
  status: options("branch ignored long porcelain short show-stash untracked-files", "-[sbz]+", "-u(?:no|normal|all)?"),
  "rev-parse": options(
    "abbrev-ref is-inside-work-tree is-shallow-repository quiet short show-prefix show-toplevel symbolic-full-name verify",
    "-q",
  ),
  "merge-base": options("all fork-point is-ancestor octopus", "-a"),
  "ls-files": options(
    "abbrev cached deleted eol error-unmatch exclude-standard full-name modified others stage",
    "-[zcdmos]+",
  ),
};

/** What a program that only reads files may be given. sort's -o, sed's script and uniq's second file are the traps. */
const READERS = {
  cat: options("number", "-[nAbsetv]+"),
  cut: options("delimiter fields characters", "-[dfcb][\\s\\S]*", "-s"),
  head: options("lines bytes", "-\\d+", "-[nc][+-]?\\d*"),
  tail: options("lines bytes", "-\\d+", "-[nc][+-]?\\d*"),
  ls: options("all almost-all human-readable recursive", "-[laAR1hdtrFS]+"),
  nl: options("body-numbering", "-b[at]?"),
  sort: options("numeric-sort reverse unique", "-[nrufVbhk]+", "-k[\\d.,nr]+", "-t[\\s\\S]"),
  wc: options("bytes lines words", "-[lwcm]+"),
  grep: options(
    `after-context before-context color context count exclude exclude-dir extended-regexp files-with-matches fixed-strings
    ignore-case include invert-match line-number max-count only-matching perl-regexp recursive regexp word-regexp`,
    "-[nilLcovwxEFPHhsqr]+",
    "-[nilLcovwxEFPHhsqr]*[ABCm]\\d*",
    "-[nilLcovwxEFPHhsqr]*e[\\s\\S]*",
  ),
};
const reader = (name) => (args, at) => checkArgs(name, args, READERS[name], at);

/** Whether grep takes one of `args` as the option --exclude-dir=.git, not as a file after `--` or the value of the option before it. */
const leavesOutGit = (args) =>
  args.some(
    (arg, i) =>
      arg === "--exclude-dir=.git" &&
      !args.slice(0, i).includes("--") &&
      !/^(-[a-zA-Z]*[eABCm]|--(regexp|include|exclude|exclude-dir|max-count|(after-|before-)?context))$/.test(args[i - 1] ?? ""),
  );

const COMMANDS = {
  git: (args, at) => {
    const [name, ...rest] = args[0] === "--no-pager" ? args.slice(1) : args;
    if (!Object.hasOwn(GIT, name ?? "")) refuse(`the review doesn't run git ${name ?? "alone"}; ${WHAT_RUNS}`);
    if (rest.some((arg) => /%[-+ ]?G/.test(arg))) refuse("a %G format starts the signature checker");
    checkArgs(`git ${name}`, rest, GIT[name], at);
  },
  gh: checkGh,
  cat: reader("cat"),
  cut: reader("cut"),
  head: reader("head"),
  tail: reader("tail"),
  ls: reader("ls"),
  nl: reader("nl"),
  sort: reader("sort"),
  wc: reader("wc"),
  grep: (args, at) => {
    checkArgs("grep", args, READERS.grep, at);
    const recursive = args.some((arg) => arg === "--recursive" || /^-[nilLcovwxEFPHhsq]*r/.test(arg));
    if (recursive && !leavesOutGit(args)) refuse("add --exclude-dir=.git to a recursive grep, or use the Grep tool");
  },
  sed: ([quiet, script, ...files], at) => {
    if (quiet !== "-n" || !/^(\d+|\$)(,(\d+|\$))?p$/.test(script ?? "")) refuse("the review runs sed only as sed -n '1,400p'");
    checkArgs("sed", files, /^$/, at);
  },
  uniq: (args) => {
    if (!args.every((arg) => /^-[cdiu]+$/.test(arg))) refuse("uniq reads only what's piped to it");
  },
  tr: free,
  echo: free,
  pwd: free,
  true: free,
  cd: (args, { root }) => {
    // cd reads -P, -- and the like as options, and goes to the home folder, whatever the pull request has by that name.
    if (args.length !== 1 || args[0].startsWith("-") || !sameDirectory(resolve(root, args[0]), root)) refuse("commands run from the checkout's root: name paths from there");
  },
};

const isJq = (value) => !/env/i.test(value); // jq's env and $ENV print the job's token
// What stays true of the commit under review. The rest (files, commits, headRefOid) is the newest head's.
const FIELDS = ["author", "baseRefName", "body", "headRefName", "isDraft", "labels", "number", "state", "title", "url"];
const isFields = (value) => value.split(",").every((field) => FIELDS.includes(field));

/** `args` are one positional that `target` accepts and flags from `flags`, each with a check of its value (or null). */
function checkFlags(name, args, target, flags) {
  const targets = [];
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (!arg.startsWith("-")) {
      targets.push(arg);
      continue;
    }
    const [, flag, attached] = arg.match(/^(-\w|--[\w-]+)(?:=([\s\S]*))?$/) ?? [];
    if (flag === undefined || !Object.hasOwn(flags, flag)) refuse(`the review doesn't run ${name} with ${JSON.stringify(arg)}`);
    if (flags[flag] === null ? attached !== undefined : !flags[flag](attached ?? args[++i] ?? "")) {
      refuse(`the review doesn't run ${name} with that ${flag}`);
    }
  }
  if (targets.length !== 1 || !target(targets[0])) refuse(`${name} takes one number, this pull request's`);
}

function checkGh([noun, verb, ...args], { pr, heredoc }) {
  const name = `gh ${noun} ${verb}`;
  const isThis = (value) => value === pr;
  if (name === "gh pr view") {
    // Not --comments: it prints strangers' comments, which nothing in the review needs.
    return checkFlags(name, args, isThis, { "--json": isFields, "--jq": isJq, "-q": isJq });
  }
  if (name === "gh pr diff") refuse("gh pr diff shows the newest head: use git diff <merge base>...<commit>");
  if (name !== "gh pr comment") refuse(`the review doesn't run ${name}; ${WHAT_RUNS}`);
  const stdin = (value) => value === "-";
  checkFlags(name, args, isThis, { "--body-file": stdin, "-F": stdin });
  if (!heredoc || args.length === 1) refuse(`post the summary as: gh pr comment ${pr} --body-file - <<'EOF'`);
}
