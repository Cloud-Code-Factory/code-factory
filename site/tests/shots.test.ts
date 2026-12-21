// @vitest-environment node
// The console's screenshot scenes (shots/scenes.ts, make site-shots): made-up data only, and each scene's PNG committed.
import { existsSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { HOME, ORG, TOKEN } from "../shots/fixtures";
import { scenes } from "../shots/scenes";

describe("the screenshot scenes", () => {
  it("have names of their own", () => {
    const names = scenes.map((s) => s.name);
    expect(new Set(names).size).toBe(names.length);
  });

  it.each(scenes.map((s) => [s.name, s] as const))("%s names only made-up repos", (_, scene) => {
    const { state } = scene;
    const repos = [
      ...state.repos.map((r) => r.name),
      ...state.jobs.map((j) => j.repo),
      ...state.needsYou.map((n) => n.repo),
      ...(state.terminals ?? []).map((t) => t.repo),
    ];
    for (const r of repos) expect(r).toMatch(new RegExp(`^${ORG}/`));
  });

  it.each(scenes.map((s) => [s.name, s] as const))("%s keeps every folder under the made-up home", (_, scene) => {
    const { state } = scene;
    const folders = [
      ...state.repos.flatMap((r) => (r.folder ? [r.folder] : [])),
      ...state.jobs.flatMap((j) => (j.worktree ? [j.worktree] : [])),
      ...(state.accounts ?? []).flatMap((a) => (a.configDir ? [a.configDir] : [])),
    ];
    for (const f of folders) expect(f.startsWith(`${HOME}/`)).toBe(true);
  });

  it("open the page with a placeholder token", () => {
    expect(TOKEN).toMatch(/^0+$/);
  });

  it.each(scenes.map((s) => [s.name]))("%s has its screenshot committed (run make site-shots)", (name) => {
    expect(existsSync(join(import.meta.dirname, "../src/assets/shots", `${name}.png`))).toBe(true);
  });
});
