// @vitest-environment node
// The console's screenshot scenes (shots/scenes.ts, make site-shots): made-up data only, and each scene's PNG committed.
import { existsSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import type { Workers } from "../../web/src/api";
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

  it.each(scenes.map((s) => [s.name, s] as const))("%s says the same of its workers and their jobs in Settings and behind them", (_, scene) => {
    const { workers } = (scene.api?.["/api/workers"] ?? { workers: [] }) as Workers;
    for (const w of workers) {
      expect(scene.state.workerHealth?.map((h) => h.worker)).toContain(w.alias);
      expect(scene.state.jobs.filter((j) => j.worker === w.alias).map((j) => j.name)).toEqual(w.jobs);
    }
  });

  it.each(scenes.map((s) => [s.name, s] as const))("%s has the next item of each repo with a queue up next", (_, { state }) => {
    const queued = state.repos.filter((r) => r.queue.length > 0).map((r) => r.name);
    expect(state.upNext.map((n) => n.repo).sort()).toEqual(queued.sort());
  });

  it("open the page with a placeholder token", () => {
    expect(TOKEN).toMatch(/^0+$/);
  });

  it.each(scenes.map((s) => [s.name]))("%s has its screenshot committed (run make site-shots)", (name) => {
    expect(existsSync(join(import.meta.dirname, "../src/assets/shots", `${name}.png`))).toBe(true);
  });
});
