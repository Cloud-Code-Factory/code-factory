import { join } from "node:path";
import { build, type Rolldown } from "vite";
import { beforeAll, describe, expect, it } from "vitest";

// The page as npm run build makes it, kept in memory: what the first load brings, and what waits for a terminal.
let files: Map<string, string>;
beforeAll(async () => {
  const out = (await build({
    root: join(import.meta.dirname, ".."),
    mode: "production",
    logLevel: "silent",
    build: { write: false },
  })) as Rolldown.RolldownOutput;
  files = new Map(out.output.map((f) => [f.fileName, f.type === "chunk" ? f.code : String(f.source)]));
}, 60_000);

const isTerminal = (text: string) => text.includes("xterm-helper-textarea") && text.includes("xterm-viewport");

describe("the built page", () => {
  it("leaves the terminal's code and CSS out of what index.html loads", () => {
    const linked = [...files.get("index.html")!.matchAll(/(?:src|href)="\/(assets\/[^"]+)"/g)].map((m) => m[1]!);
    expect(linked.map((f) => f.replace(/.*\./, "")).sort()).toEqual(["css", "js"]);
    for (const f of linked) {
      // console.css and keyboardFit.ts may name xterm's input; only xterm itself has its viewport.
      expect(files.get(f), f).toBeDefined();
      expect(files.get(f), f).not.toContain("xterm-viewport");
    }
    // It is in files of its own: one script, one stylesheet.
    const later = [...files].filter(([f, text]) => !linked.includes(f) && isTerminal(text)).map(([f]) => f.replace(/.*\./, ""));
    expect(later.sort()).toEqual(["css", "js"]);
  });

  // internal/server's assetName: GET /assets/{file} answers 404 to any other name.
  it("names every asset as the server's /assets/{file} route takes it", () => {
    const assets = [...files.keys()].filter((f) => f.startsWith("assets/"));
    expect(assets.length).toBeGreaterThanOrEqual(4);
    for (const f of assets) expect(f).toMatch(/^assets\/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/);
  });
});
