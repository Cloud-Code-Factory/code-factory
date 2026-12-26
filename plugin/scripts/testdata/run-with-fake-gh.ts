// Runs one of the plugin's scripts as a command, with a fake `gh` (fake-gh.ts) first on PATH.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const fakeGh = fileURLToPath(new URL("./fake-gh.ts", import.meta.url));

export interface Reply {
  stdout?: string;
  stderr?: string;
  status?: number;
}
/** Replies per command, keyed by its first two words ("pr view"), in order, the last repeated. */
export type Scenario = Record<string, Reply[]>;

export function runWithFakeGh(
  script: string,
  scenario: Scenario,
  opts: { args?: string[]; env?: Record<string, string>; cwd?: string } = {},
) {
  const dir = mkdtempSync(join(tmpdir(), "fake-gh-"));
  const gh = join(dir, "gh");
  writeFileSync(gh, `#!/bin/sh\nexec "${process.execPath}" "${fakeGh}" "$@"\n`);
  chmodSync(gh, 0o755);
  writeFileSync(join(dir, "scenario.json"), JSON.stringify(scenario));
  const result = spawnSync(process.execPath, [script, ...(opts.args ?? [])], {
    encoding: "utf8",
    cwd: opts.cwd,
    env: {
      ...process.env,
      PATH: `${dir}:${process.env.PATH}`,
      FAKE_GH_SCENARIO: join(dir, "scenario.json"),
      FAKE_GH_LOG: join(dir, "calls.log"),
      ...opts.env,
    },
  });
  let calls: string[][] = [];
  try {
    calls = readFileSync(join(dir, "calls.log"), "utf8")
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line) as string[]);
  } catch {
    // gh was never called
  }
  rmSync(dir, { recursive: true, force: true });
  return { ...result, calls };
}
