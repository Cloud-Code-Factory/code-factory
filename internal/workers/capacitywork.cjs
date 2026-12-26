// One copy of a capacity test's workload (internal/capacity), which stands for one busy implementer. The test copies this
// file to its folder on the worker and runs it there, so it needs nothing but Node and git, and downloads nothing.
//
//   node work.cjs <number> <memory> <units> <folder> <mark>
//
// It fills memory bytes with random data, which no OS can compress away, and does units of work on about one CPU: hashing
// that memory, compressing and parsing text, and git commits and clones of a small repo it makes in the folder. It prints
// "<number> 0" on file descriptor 3 once that is done, and holds its memory until its input ends, which is when every copy
// of the round is done. mark is only there to be seen among its arguments and git's: it says whose process it is.
"use strict";
const { execFileSync } = require("node:child_process");
const { createHash, randomFillSync } = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const zlib = require("node:zlib");

const MB = 1 << 20;
const PIECE = 32 * MB;
// What a unit does. The amount of work is fixed, whatever the machine.
const HASHED = 224 * MB;
const PASSES = 7; // of the text through gzip and JSON
const FILES = 60; // written and committed

const [number, memory, units, folder, mark] = process.argv.slice(2);

// git with none of the machine's settings: a missing identity, commit signing, hooks or a template there can't fail a copy.
// GIT_CONFIG_GLOBAL is git 2.32's; an older one finds no settings in a home of the copy's own.
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith("GIT_")));
Object.assign(env, {
  HOME: folder,
  XDG_CONFIG_HOME: folder,
  LC_ALL: "C",
  GIT_CONFIG_NOSYSTEM: "1",
  GIT_CONFIG_GLOBAL: "/dev/null",
  GIT_TERMINAL_PROMPT: "0",
  GIT_AUTHOR_NAME: "Capacity test",
  GIT_AUTHOR_EMAIL: "capacity-test@example.com",
  GIT_COMMITTER_NAME: "Capacity test",
  GIT_COMMITTER_EMAIL: "capacity-test@example.com",
});
// One thread, as the CPU's part is one, and nothing left in the background.
const settings = ["core.hooksPath=/dev/null", "commit.gpgSign=false", "gc.auto=0", "maintenance.auto=false", "core.fsmonitor=false",
  "pack.threads=1", "index.threads=1", "code-factory.test=" + mark].flatMap((s) => ["-c", s]);
const git = (...args) => execFileSync("git", [...settings, ...args], { cwd: folder, env, stdio: ["ignore", "ignore", "pipe"] });

// The same text on every machine and in every copy.
let seed = 42;
const random = (n) => {
  seed = (Math.imul(seed, 1103515245) + 12345) >>> 0;
  return (seed >>> 8) % n;
};
const words = Array.from({ length: 2000 }, () => Array.from({ length: 3 + random(8) }, () => String.fromCharCode(97 + random(26))).join(""));
const line = () => Array.from({ length: 8 }, () => words[random(words.length)]).join(" ");
const text = (lines) => Array.from({ length: lines }, line).join("\n") + "\n";

function main() {
  fs.mkdirSync(folder, { recursive: true });
  const held = (globalThis.held = []); // kept there until the process ends
  for (let left = Number(memory); left > 0; left -= PIECE) held.push(randomFillSync(Buffer.allocUnsafeSlow(Math.min(left, PIECE))));

  const records = JSON.stringify(Array.from({ length: 6000 }, (_, id) => ({ id, name: line(), tags: [line(), line()], size: random(1e6) })));
  const repo = path.join(folder, "repo");
  git("init", "-q", "--template=", repo);
  git("-C", repo, "config", "pack.threads", "1"); // a clone's other side doesn't take -c

  let piece = 0;
  for (let unit = 0; unit < Number(units); unit++) {
    const hash = createHash("sha256");
    for (let done = 0; done < HASHED && held.length > 0; piece++) {
      const b = held[piece % held.length];
      hash.update(b);
      done += b.length;
    }
    hash.digest();
    for (let pass = 0; pass < PASSES; pass++) {
      const back = JSON.parse(zlib.gunzipSync(zlib.gzipSync(records)).toString());
      if (JSON.stringify(back).length !== records.length) throw new Error("what was compressed didn't come back the same");
    }
    const into = path.join(repo, `part-${unit}`);
    fs.mkdirSync(into);
    for (let i = 0; i < FILES; i++) fs.writeFileSync(path.join(into, `file-${i}.txt`), text(10 + random(60)));
    git("-C", repo, "add", "-A");
    git("-C", repo, "commit", "-q", "-m", `Part ${unit}`);
    const clone = path.join(folder, "clone");
    git("clone", "-q", "--no-local", "--template=", repo, clone);
    fs.rmSync(clone, { recursive: true });
  }

  fs.writeSync(3, `${number} 0\n`);
  process.stdin.on("end", () => process.exit(0));
  process.stdin.on("error", () => process.exit(0));
  process.stdin.resume();
}

try {
  main();
} catch (err) {
  console.error(String(err.stderr || "") || err.stack);
  process.exit(1);
}
