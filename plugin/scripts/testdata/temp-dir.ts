// Temporary folders for vitest's tests, each removed as the test that made it finishes. Not as the process exits: vitest
// ends its workers without that.
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { onTestFinished } from "vitest";

/** A new, empty folder whose name starts with `prefix`, for the test that is running. */
export function tempDir(prefix: string): string {
  const dir = mkdtempSync(join(tmpdir(), prefix));
  onTestFinished(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
}
