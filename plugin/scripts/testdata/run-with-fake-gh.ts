// Runs one of the plugin's scripts with a fake `gh` (fake-gh.ts): as a command, or in this process, which is far cheaper.
import { spawnSync, type SpawnSyncOptions, type SpawnSyncReturns } from "node:child_process";
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { vi } from "vitest";

import { answer, type Reply } from "./fake-gh.ts";

export type { Reply };

const fakeGh = fileURLToPath(new URL("./fake-gh.ts", import.meta.url));

/** Replies per command, keyed by its first two words ("pr view"), in order, the last repeated. */
export type Scenario = Record<string, Reply[]>;

interface Options {
  args?: string[];
  env?: Record<string, string>;
  cwd?: string;
}

/** Calls `run` with the environment that puts a fake `gh` first on PATH, and adds the calls made to it to the result. */
function withFakeGh<T extends object>(scenario: Scenario, opts: Options, run: (env: Record<string, string>) => T) {
  const dir = mkdtempSync(join(tmpdir(), "fake-gh-"));
  try {
    const gh = join(dir, "gh");
    writeFileSync(gh, `#!/bin/sh\nexec "${process.execPath}" "${fakeGh}" "$@"\n`);
    chmodSync(gh, 0o755);
    writeFileSync(join(dir, "scenario.json"), JSON.stringify(scenario));
    const result = run({
      PATH: `${dir}:${process.env.PATH}`,
      FAKE_GH_SCENARIO: join(dir, "scenario.json"),
      FAKE_GH_LOG: join(dir, "calls.log"),
      ...opts.env,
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
    return { ...result, calls };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

/** Runs `script` as a command, in a process of its own. */
export function runWithFakeGh(script: string, scenario: Scenario, opts: Options = {}) {
  return withFakeGh(scenario, opts, (env) =>
    spawnSync(process.execPath, [script, ...(opts.args ?? [])], {
      encoding: "utf8",
      cwd: opts.cwd,
      env: { ...process.env, ...env },
    }),
  );
}

/**
 * Calls a script's `main` in this process instead, answering its own `gh` calls here too. Every other command it runs is
 * real, and finds the fake `gh` on PATH. The test file must mock node:child_process with a spawnSync that is
 * `vi.fn(<the real one>)`, and `main` must do all its work before it returns, starting `gh` with spawnSync only.
 */
export function callWithFakeGh(main: (args: string[]) => number, scenario: Scenario, opts: Options = {}) {
  const real = vi.mocked(spawnSync).getMockImplementation()!;
  return withFakeGh(scenario, opts, (env) => {
    const gh = vi.mocked(spawnSync).mockImplementation(((command: string, args: string[], options?: SpawnSyncOptions) =>
      command === "gh" ? spawned(answer(args), options?.encoding) : real(command, args, options)) as typeof spawnSync);
    const printed = { stdout: "", stderr: "" };
    const writes = (["stdout", "stderr"] as const).map((name) =>
      vi.spyOn(process[name], "write").mockImplementation((chunk) => {
        printed[name] += String(chunk);
        return true;
      }),
    );
    const cwd = process.cwd();
    const was = Object.keys(env).map((name) => [name, process.env[name]] as const);
    try {
      Object.assign(process.env, env);
      if (opts.cwd !== undefined) process.chdir(opts.cwd);
      return { status: main(opts.args ?? []), ...printed };
    } finally {
      process.chdir(cwd);
      for (const [name, value] of was) {
        if (value === undefined) delete process.env[name];
        else process.env[name] = value;
      }
      for (const write of writes) write.mockRestore();
      gh.mockReset(); // back to the real one
    }
  });
}

/** What spawnSync returns for a `gh` that gave this reply: text with an encoding, bytes without. */
function spawned(reply: Reply, encoding?: SpawnSyncOptions["encoding"]): SpawnSyncReturns<string | Buffer> {
  const output = (text = "") => (encoding === undefined || encoding === null || encoding === "buffer" ? Buffer.from(text) : text);
  const [stdout, stderr] = [output(reply.stdout), output(reply.stderr)];
  return { pid: 0, output: [null, stdout, stderr], stdout, stderr, status: reply.status ?? 0, signal: null };
}
