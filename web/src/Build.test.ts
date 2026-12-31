import { readdirSync, readFileSync } from "node:fs";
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
  const linkedBy = (page: string) => [...files.get(page)!.matchAll(/(?:src|href)="\/(assets\/[^"]+)"/g)].map((m) => m[1]!);

  it("leaves the terminal's code and CSS out of what index.html loads", () => {
    const linked = linkedBy("index.html");
    // Its own script and stylesheet, and the script it shares with the wall display (React).
    expect(linked.map((f) => f.replace(/.*\./, "")).sort()).toEqual(["css", "js", "js"]);
    for (const f of linked) {
      // console.css and keyboardFit.ts may name xterm's input; only xterm itself has its viewport.
      expect(files.get(f), f).toBeDefined();
      expect(files.get(f), f).not.toContain("xterm-viewport");
      expect(files.get(f), f).not.toContain("/api/term/access"); // what its connection asks (socket.ts)
    }
    // It is in files of its own: one script, one stylesheet.
    expect([...files].filter(([, text]) => text.includes("/api/term/access"))).toHaveLength(1);
    const later = [...files].filter(([f, text]) => !linked.includes(f) && isTerminal(text)).map(([f]) => f.replace(/.*\./, ""));
    expect(later.sort()).toEqual(["css", "js"]);
  });

  // The browser downloads a font only for a character in its unicode-range that no font before it in the list has.
  it("brings the icons' font with the terminal's CSS, for icons only", () => {
    const fonts = [...files.keys()].filter((f) => f.endsWith(".woff2"));
    expect(fonts).toHaveLength(1);
    const naming = [...files].filter(([, text]) => text.includes(fonts[0]!));
    expect(naming).toHaveLength(1); // no page preloads it
    const [css, text] = naming[0]!;
    expect(css).toMatch(/\.css$/);
    expect(isTerminal(text)).toBe(true);
    const face = /@font-face\s*\{[^}]*\}/.exec(text)![0];
    expect(face).toMatch(/font-family:\s*["']?Code Factory Symbols["']?[;}]/);
    expect(face).toContain(`url(/${fonts[0]})`);
    const ranges = /unicode-range:([^;}]+)/i.exec(face)![1]!.split(",").map((r) => {
      const [from, to] = r.trim().replace(/^U\+/i, "").split("-");
      return [parseInt(from!, 16), parseInt(to ?? from!, 16)] as const;
    });
    const covers = (c: number) => ranges.some(([from, to]) => from <= c && c <= to);
    // Powerline, Devicons, Font Awesome, Octicons, and the first and last of Material Design's.
    for (const c of [0xe0b0, 0xe0d7, 0xe700, 0xf015, 0xf533, 0xf0001, 0xf1af0]) expect(covers(c), c.toString(16)).toBe(true);
    // Letters, box drawing, and the prompt mark and lightning that ordinary fonts have.
    for (const c of ["W", "é", "─", "█", "❯", "⚡", "漢", "😀"]) expect(covers(c.codePointAt(0)!), c).toBe(false);
  });

  it("gives the wall display a page of its own, with none of the terminal's code or the splash screen", () => {
    const linked = linkedBy("display.html");
    expect(linked.map((f) => f.replace(/.*\./, "")).sort()).toEqual(["css", "js", "js"]);
    for (const f of linked) {
      expect(files.get(f), f).toBeDefined();
      expect(files.get(f), f).not.toMatch(/xterm|LiveTerminal|WebSocket/);
      // Nothing on it moves: its one animation is the fade between dimmed and not.
      if (f.endsWith(".css")) expect(files.get(f)!.replace(/::view-transition-(old|new)\(root\)\{[^}]*\}/g, ""), f).not.toMatch(/@keyframes|animation|transition/);
    }
    // Its own script runs again under another address (newPage.ts): a script that imports it would run it twice.
    const own = linked.find((f) => f.startsWith("assets/display-"))!.replace("assets/", "");
    for (const [f, text] of files) if (f.endsWith(".js")) expect(text, f).not.toContain(own);
    expect(files.get("display.html")).not.toContain("splash");
    expect(files.get("display.html")).toContain('<meta name="display-page" content="'); // the server fills it in
  });

  // internal/server's assetName: GET /assets/{file} answers 404 to any other name.
  it("names every asset as the server's /assets/{file} route takes it", () => {
    const assets = [...files.keys()].filter((f) => f.startsWith("assets/"));
    expect(assets.length).toBeGreaterThanOrEqual(4);
    for (const f of assets) expect(f).toMatch(/^assets\/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/);
  });
});

describe("the built page's splash screen", () => {
  const icons = join(import.meta.dirname, "../public/icons");
  const built = () => new DOMParser().parseFromString(files.get("index.html")!, "text/html");
  const links = () => [...built().querySelectorAll('link[rel="apple-touch-startup-image"]')];

  // iOS takes a launch image only when its pixels are exactly the screen's.
  it("links a launch image for each screen, of exactly that screen's pixels", () => {
    expect(links().length).toBeGreaterThan(0);
    for (const link of links()) {
      const media = link.getAttribute("media")!;
      const m =
        /^screen and \(device-width: (\d+)px\) and \(device-height: (\d+)px\) and \(-webkit-device-pixel-ratio: (\d)\) and \(orientation: (portrait|landscape)\)$/.exec(media);
      expect(m, media).not.toBeNull();
      const [w, h, ratio] = [Number(m![1]), Number(m![2]), Number(m![3])];
      const want = m![4] === "portrait" ? [w * ratio, h * ratio] : [h * ratio, w * ratio];
      const name = /^\/icons\/([A-Za-z0-9][A-Za-z0-9._-]*\.png)$/.exec(link.getAttribute("href")!)?.[1];
      expect(name, "a name the server's /icons/{file} route takes").toBeDefined();
      const png = readFileSync(join(icons, name!));
      expect(png.subarray(1, 4).toString()).toBe("PNG");
      // The width and height in the PNG's header chunk.
      expect([png.readUInt32BE(16), png.readUInt32BE(20)], name).toEqual(want);
    }
  });

  it("links every launch image there is, each screen once", () => {
    const hrefs = links().map((l) => l.getAttribute("href")!.replace("/icons/", ""));
    expect(new Set(links().map((l) => l.getAttribute("media"))).size).toBe(hrefs.length);
    expect([...hrefs].sort()).toEqual(readdirSync(icons).filter((f) => f.startsWith("launch-")).sort());
  });

  // Without it iOS opens the console as an app all the same, but leaves the launch images alone.
  it("says it is a web app, which iOS needs to take the launch images", () => {
    expect(built().querySelector('meta[name="apple-mobile-web-app-capable"]')?.getAttribute("content")).toBe("yes");
  });

  it("is the robot without its plate, in the page itself, so it needs no script", () => {
    const splash = built().getElementById("splash")!;
    expect(splash.getAttribute("aria-hidden")).toBe("true");
    expect(splash.closest("#root")).toBeNull();
    expect(splash.querySelectorAll("svg rect").length).toBeGreaterThan(5);
    expect(splash.innerHTML).not.toContain("plate");
    // The Content-Security-Policy lets no inline script run.
    for (const s of built().querySelectorAll("script")) expect(s.getAttribute("src")).toMatch(/^\/assets\//);
  });

  it("shows only in the installed app", () => {
    const css = [...built().querySelectorAll("style")].map((s) => s.textContent).join("");
    const [tab, app] = css.split("@media (display-mode: standalone) {");
    expect(tab!.trim()).toBe("#splash { display: none; }");
    expect(app).toMatch(/#splash \{ display: block; position: fixed; inset: 0;/);
    // The rules after it, for an iPhone's or iPad's screen, only place the robot.
    expect(app!.split("@media").slice(1).every((r) => /\{ #splash \{ --screen-height: \d+px; \} \}\s*$/.test(r))).toBe(true);
  });
});
