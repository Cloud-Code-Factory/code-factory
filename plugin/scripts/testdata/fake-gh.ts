// A stand-in for `gh`, put on PATH by tests as an executable named `gh`. It answers from a
// scenario file (FAKE_GH_SCENARIO): a list of replies per command, keyed by its first two words
// ("pr view", "pr checks"), given in order with the last one repeated. Every call is appended to
// FAKE_GH_LOG, one JSON array of arguments per line.
import { appendFileSync, readFileSync, writeFileSync } from "node:fs";

export interface Reply {
  stdout?: string;
  stderr?: string;
  status?: number;
}

/** Logs one call and takes its reply from the scenario file. */
export function answer(args: string[]): Reply {
  appendFileSync(process.env.FAKE_GH_LOG!, JSON.stringify(args) + "\n");

  const scenarioFile = process.env.FAKE_GH_SCENARIO!;
  const scenario = JSON.parse(readFileSync(scenarioFile, "utf8")) as Record<string, Reply[]>;
  const key = args.slice(0, 2).join(" ");
  const replies = scenario[key];
  if (!replies || replies.length === 0) return { stderr: `fake gh: no reply for "${key}"\n`, status: 99 };
  const reply = replies.length > 1 ? replies.shift()! : replies[0];
  writeFileSync(scenarioFile, JSON.stringify(scenario));
  return reply;
}

if (import.meta.main) {
  const reply = answer(process.argv.slice(2));
  if (reply.stdout) process.stdout.write(reply.stdout);
  if (reply.stderr) process.stderr.write(reply.stderr);
  process.exitCode = reply.status ?? 0; // not exit(): that would cut off a long reply still being written to the pipe
}
