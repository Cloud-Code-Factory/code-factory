import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Read from disk: Vitest hands a test an empty stylesheet for a CSS import, ?raw included.
const css = readFileSync(join(import.meta.dirname, "console.css"), "utf8");

// The console fills the window and no more: the page is a column as tall as the window, the workspace takes
// what the header, the banners and any problem lines leave it, and the desk flexes into that, so the taskbar under it
// stays on screen. jsdom lays nothing out, so these read the stylesheet's rules: what a browser does with them is
// checked by eye.

// rule is the declarations of the stylesheet's first rule whose selector list is exactly selector.
function rule(selector: string): Record<string, string> {
  const flat = css.replace(/\/\*[\s\S]*?\*\/|@import[^;]*;/g, "");
  const re = /([^{}]+)\{([^{}]*)\}/g;
  for (let m = re.exec(flat); m; m = re.exec(flat)) {
    if (m[1]!.trim().replace(/\s+/g, " ") !== selector) continue;
    const decls: Record<string, string> = {};
    for (const d of m[2]!.split(";")) {
      const at = d.indexOf(":");
      if (at > 0) decls[d.slice(0, at).trim()] = d.slice(at + 1).trim();
    }
    return decls;
  }
  throw new Error(`no rule for ${selector}`);
}

describe("the console's layout", () => {
  it("makes the page a column as tall as the window", () => {
    expect(rule("#root")).toMatchObject({ display: "flex", "flex-direction": "column", height: "100dvh" });
    expect(rule("main")).toMatchObject({ flex: "1", "min-height": "0", "flex-direction": "column" });
  });

  it("gives the workspace, side panel and desk the height that's left, with no fixed offsets", () => {
    expect(rule(".workspace")).toMatchObject({ flex: "1" });
    expect(rule(".side")["max-height"]).toBeUndefined();
    expect(rule(".side")).toMatchObject({ "overflow-y": "auto", "align-self": "stretch" });
    expect(rule(".desk")).toMatchObject({ flex: "1" });
    expect(rule(".desk").height).toBeUndefined();
    expect(css).not.toMatch(/100vh - \d+px/);
  });

  // A short window (banners, problem lines) doesn't squeeze the desk to a sliver: the desk
  // keeps a floor, nothing between it and main lets it shrink below that, and main scrolls to reach the taskbar.
  it("keeps a floor under the desk, main scrolling to reach the taskbar below it", () => {
    expect(parseInt(rule(".desk")["min-height"] ?? "0", 10)).toBeGreaterThanOrEqual(200);
    expect(rule(".workspace > section.desktop")["min-height"]).toBeUndefined();
    expect(rule(".workspace")["min-height"]).toBeUndefined();
    // the side panel's content doesn't set the workspace's height: it scrolls inside it
    expect(rule(".side")).toMatchObject({ contain: "size" });
    expect(rule('.side[data-open="false"]')).toMatchObject({ contain: "none" });
    expect(rule("main")).toMatchObject({ "overflow-y": "auto" });
  });

  // The notice of a copy lies over the terminal's screen: it takes no room from it and no clicks or drags.
  it("lays a shell's copy notice over the terminal without resizing it or taking its clicks", () => {
    expect(rule(".terminal-notice")).toMatchObject({ position: "relative", flex: "none", height: "0", "pointer-events": "none" });
    expect(rule(".terminal-notice > span")).toMatchObject({ position: "absolute" });
  });

  // The Needs you chip is as wide whatever it counts, so no other header item moves; its list lies over the page and
  // scrolls inside itself.
  it("reserves the Needs you chip's longest count, and caps its list, over the page", () => {
    expect(rule("header.top .needs-chip::before")).toMatchObject({ content: '"999 need you"', visibility: "hidden" });
    expect(rule("header.top .machines-popover, header.top .estimate-popover, header.top .needs-popover")).toMatchObject({ position: "absolute" });
    expect(rule("header.top .needs-popover")).toMatchObject({ "max-height": "60vh", "overflow-y": "auto" });
    expect(Number(rule("header.top")["z-index"])).toBeGreaterThan(0);
    expect(rule('.needs-popover > [role="alert"]')).toMatchObject({ position: "sticky", top: "0" });
  });

  // On a phone the header's popovers span it, each under its chip's own row. In the sticky header, WebKit puts a fixed one
  // with top: auto too low by as far as the page is scrolled, so they are absolute, placed in the header.
  it("places a phone's header popovers in the header, under their chips, never fixed", () => {
    const across = { top: "auto", left: "var(--s2)", right: "var(--s2)", width: "auto", "max-width": "none" };
    expect(rule("header.top")).toMatchObject({ position: "sticky" });
    expect(rule("header.top .machines-popover.compact, header.top .estimate-popover.compact")).toMatchObject(across);
    expect(rule("header.top :is(.machines-wrap, .estimate-wrap):has(> .compact)")).toMatchObject({ position: "static" });
    const phone = rulesIn("(max-width: 600px)");
    expect(phone.get(".remote-popover")).toMatchObject(across);
    expect(phone.get(".remote-chip-wrap")).toMatchObject({ position: "static" });
    expect(rule(".remote-popover")).toMatchObject({ position: "absolute" });

    const fixed = [...css.replace(/\/\*[\s\S]*?\*\//g, "").matchAll(/([^{}]+)\{([^{}]*)\}/g)]
      .filter((m) => /\.(machines|estimate|remote|needs)-popover/.test(m[1]!) && /position:\s*fixed/.test(m[2]!))
      .map((m) => m[1]!.trim());
    expect(fixed).toEqual([]);
  });

  it("lays a taskbar button's badge over it, so the button's width, and the taskbar's scrollbar, never change with it", () => {
    expect(rule(".task > .badge")).toMatchObject({ position: "absolute" });
  });

  it("keeps a full window's reason to one line, in the room its heading leaves but never none, cutting the name short first", () => {
    expect(rule(".win-name")).toMatchObject({ overflow: "hidden" });
    expect(rule(".win-why")).toMatchObject({ flex: "1 1 0", "min-width": "10em", overflow: "hidden", "text-overflow": "ellipsis", "white-space": "nowrap" });
    expect(rule(".win-title")).toMatchObject({ height: "36px" });
  });

  // Stop, a hand, and the X at the far right: a finger's size on a phone, and a long name gives way before them.
  it("never shrinks a title bar's icon buttons, and makes them 44px on a phone", () => {
    expect(rule(".win-title :is(.icon-button, .win-close)")).toMatchObject({ flex: "none" });
    expect(rulesIn("(max-width: 900px)").get(".win-full[data-phone] .win-title :is(.icon-button, .win-close)")).toMatchObject({ width: "44px", height: "44px" });
    expect(rule('.win-title > [role="alert"]')).toMatchObject({ "max-width": "50%", overflow: "hidden", "text-overflow": "ellipsis" });
  });

  it("keeps the header, banners and problem lines at their own height, taking it from the desk", () => {
    expect(rule("main > *")).toMatchObject({ "flex-shrink": "0" });
    expect(rule(".taskbar")).toMatchObject({ "flex-shrink": "0" });
  });

  // The side panel's rail stays put while the view beside it scrolls; hidden, the panel is only the rail. On a
  // narrow screen the panel, with no rail, stacks full width.
  it("keeps the rail in view beside the scrolling view, and stacks the panel on a narrow screen", () => {
    expect(rule(".side-rail")).toMatchObject({ position: "sticky", top: "0", "flex-direction": "column" });
    expect(rule(".side-body")).toMatchObject({ flex: "1", "min-width": "0" });
    expect(rule('.side[data-open="false"]')).toMatchObject({ width: "min-content" });
    const narrow = css.slice(css.indexOf("@media (max-width: 900px)"));
    expect(narrow).toMatch(/\.side \{[^}]*flex-direction: column;/);
  });

  // A phone: the tab bar sits along the bottom inside the safe area, the page's end clear of it; the desk holds
  // only a window full screen, which fills the visual viewport, so with the keyboard up it fits the space above it.
  it("lays a phone's tab bar along the bottom and fits a window full screen to the visual viewport", () => {
    expect(rule(".phone-tabs")).toMatchObject({ position: "fixed", bottom: "0", left: "0", right: "0" });
    expect(rule(".phone-tabs").padding).toContain("env(safe-area-inset-bottom)");
    expect(rule(".side-body[hidden], .side[hidden]")).toMatchObject({ display: "none" });
    const narrow = rulesIn("(max-width: 900px)");
    expect(narrow.get("main")!["padding-bottom"]).toContain("var(--phone-tabs-h)");
    expect(narrow.get(".win-full[data-phone]")).toMatchObject({
      inset: "var(--vv-top, 0) 0 auto 0",
      height: "var(--vv-height, 100dvh)",
      // the header stays in the page behind it: painted over wherever the fitted window doesn't reach
      "box-shadow": "0 0 0 100vmax var(--bg)",
    });
    expect(Number(rule(".win-full")["z-index"])).toBeGreaterThan(Number(rule("header.top")["z-index"]));
    expect(narrow.get(".desktop[data-narrow] .desk")).toMatchObject({ "min-height": "0", flex: "none" });
    expect(css).not.toMatch(/win-stacked|\.stack \{/);
  });

  it("pushes whatever follows a repo's name to the header's right end, the gear last", () => {
    expect(rule(".repo-head > h2 + *")).toMatchObject({ "margin-left": "auto" });
    expect(rule(".repo-summary")["margin-left"]).toBeUndefined();
  });

  it("centres the header's Needs you between two sides that grow alike and wrap before they overlap", () => {
    expect(rule("header.top .header-left, header.top .header-right")).toMatchObject({ flex: "1 1 0", "min-width": "max-content" });
    expect(rule("header.top .header-right")).toMatchObject({ "justify-content": "flex-end" });
    expect(rule("header.top .memory-pause")).toMatchObject({ flex: "1 0 100%" });
    expect(rule("header.top .slow-mac")).toMatchObject({ flex: "1 0 100%" });
  });

  it("gives each of the header's sides a line of its own on a narrow screen, Remote and the icons at the right", () => {
    const narrow = rulesIn("(max-width: 900px)");
    expect(narrow.get("header.top .header-left, header.top .header-right")).toMatchObject({ flex: "1 0 100%", "min-width": "0", "flex-wrap": "wrap" });
    expect(narrow.get("header.top .header-right:empty")).toMatchObject({ display: "none" });
    expect(narrow.get("header.top .header-left > :is(.remote-chip, .remote-chip-wrap), header.top .header-icons")).toMatchObject({ "margin-left": "auto" });
  });

  // The Guide link and the Settings gear share one box to sit side by side; the link has the button's square and look,
  // not a link's colour and underline.
  it("draws the header's Guide link as the Settings gear's pair", () => {
    expect(rule("header.top .header-icons")).toMatchObject({ display: "inline-flex" });
    expect(rule("button.icon-button, a.icon-button")).toMatchObject({ width: "2em", height: "2em", padding: "0" });
    expect(rule("a.icon-button, a.button")).toMatchObject({ color: "inherit", "text-decoration": "none", background: "var(--control)" });
    expect(rule("a.icon-button:focus-visible, a.button:focus-visible")).toMatchObject({ outline: "2px solid var(--accent)" });
  });

  // The Terminals view's rows: the name is cut short rather than the buttons moved, a group that doesn't fit beside it goes
  // to a line of its own at the right edge, and the text has its own lines below.
  it("keeps a Terminals view row's buttons at its right edge, whatever its name and text", () => {
    expect(rule(".run-head")).toMatchObject({ display: "flex", "flex-wrap": "wrap", "justify-content": "flex-end" });
    expect(rule(".run-name")).toMatchObject({ flex: "1 1 7rem", "min-width": "0", overflow: "hidden", "text-overflow": "ellipsis", "white-space": "nowrap" });
    expect(rule(".run-buttons")).toMatchObject({ "justify-content": "flex-end" });
    expect(rule(".run-head, .run-facts")).toMatchObject({ flex: "0 0 100%", "min-width": "0" });
  });

  // A repo with hundreds of items: an open section stops at about half the window and scrolls inside itself, so
  // the sections under it stay in reach.
  it("caps an open queue, Held out or Skipped section's height, and scrolls it inside itself", () => {
    expect(rule(".repo-body > .section-scroll")).toMatchObject({ "max-height": "50vh", "overflow-y": "auto" });
  });

  // A long option: a By hand on option with its reason, or a long account name in Account, doesn't push its
  // select past the repo panel. Every select stops at its box's width and may shrink below its longest option; the
  // boxes that hold one (the panel's body, its row, the label) may shrink too; and a label (By hand on's apart) wraps its
  // select under its text when both don't fit, the select then filling the line.
  it("keeps a select inside its repo panel however long its options, wrapping it under its label", () => {
    expect(rule("select")).toMatchObject({ "max-width": "100%", "min-width": "0" });
    expect(rule(".repo-body")).toMatchObject({ "min-width": "0" });
    expect(rule(".repo-body > p, .repo-body > div")).toMatchObject({ "min-width": "0", "max-width": "100%" });
    expect(rule("label:has(> select)")).toMatchObject({ "flex-wrap": "wrap", "min-width": "0", "max-width": "100%" });
    expect(rule("label:has(> select) > select")).toMatchObject({ flex: "1 1 auto" });
  });

  // The row wraps against the menu's flex-basis, its narrowest, and the menu grows from there to its usual width: so it
  // gives up width before Shell and Claude move, and they move together.
  it("shrinks the By hand on menu before its row wraps, and keeps Shell and Claude together", () => {
    const menu = rule(".machine-menu");
    const select = rule(".machine-menu select");
    expect(menu).toMatchObject({ display: "flex", "min-width": "0", "max-width": "max-content" });
    expect(menu.flex).toMatch(/^1 1 [\d.]+rem$/);
    expect(select).toMatchObject({ width: "12.25rem", flex: "0 1 auto" });
    expect(rule(".machine-menu > label")).toMatchObject({ "flex-wrap": "nowrap", "white-space": "nowrap" });
    expect(rule(".terminal-buttons")).toMatchObject({ display: "flex", flex: "none" });
  });

  // A name too long for its button is cut short, not the worker's tag after it; a very long alias is cut at a width
  // that leaves the name some of the button.
  it("cuts a taskbar button's name before its worker, and leaves the name room", () => {
    const button = parseInt(rule(".task")["max-width"] ?? "0", 10);
    const tag = rule(".task-worker");
    expect(rule(".task-label")).toMatchObject({ overflow: "hidden", "text-overflow": "ellipsis" });
    expect(tag).toMatchObject({ "flex-shrink": "0", overflow: "hidden", "text-overflow": "ellipsis", "box-sizing": "border-box" });
    expect(parseInt(tag["max-width"] ?? "", 10)).toBeLessThanOrEqual(button / 2);
  });

  // Full window: the window covers the page but the taskbar's strip along the bottom, and the taskbar is drawn
  // over the page there, so its buttons switch full window to another window or leave it. The window's terminal fits
  // the height left (it refits on its box's resize), and the page behind still doesn't scroll.
  it("leaves the taskbar on screen under a full window, the window filling the rest", () => {
    const h = rule(":root")["--taskbar-full-h"];
    expect(h).toMatch(/^\d+px$/);
    expect(rule(".win-full")).toMatchObject({ position: "fixed", inset: "0 0 var(--taskbar-full-h) 0" });
    const bar = rule(".desktop:has(.win-full) > .taskbar");
    expect(bar).toMatchObject({
      position: "fixed",
      left: "0",
      right: "0",
      bottom: "0",
      height: "var(--taskbar-full-h)",
      "box-sizing": "border-box",
    });
    expect(Number(bar["z-index"])).toBeGreaterThan(Number(rule(".win-full")["z-index"]));
    expect(rule("body:has(.win-full),\nbody:has(.win-full) main".replace("\n", " "))).toMatchObject({ overflow: "hidden" });
  });
});

// rulesIn is every rule inside the stylesheet's @media blocks with exactly this query, selector to declarations.
function rulesIn(query: string): Map<string, Record<string, string>> {
  const flat = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const out = new Map<string, Record<string, string>>();
  for (let at = flat.indexOf(`@media ${query} {`); at >= 0; at = flat.indexOf(`@media ${query} {`, at + 1)) {
    let depth = 0;
    let end = flat.indexOf("{", at);
    for (; end < flat.length; end++) {
      if (flat[end] === "{") depth++;
      if (flat[end] === "}" && --depth === 0) break;
    }
    const body = flat.slice(flat.indexOf("{", at) + 1, end);
    for (const m of body.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      const decls: Record<string, string> = {};
      for (const d of m[2]!.split(";")) {
        const i = d.indexOf(":");
        if (i > 0) decls[d.slice(0, i).trim()] = d.slice(i + 1).trim().replace(/\s+/g, " ");
      }
      out.set(m[1]!.trim().replace(/\s+/g, " "), { ...out.get(m[1]!.trim().replace(/\s+/g, " ")), ...decls });
    }
  }
  return out;
}

// Settings' tabs and the modals: jsdom lays nothing out, so these read the rules; how they look in a browser is
// checked by eye (and in the site's screenshots).
describe("the Settings modal's layout", () => {
  it("caps a modal at the dynamic viewport, a column whose tab panel is the part that scrolls", () => {
    expect(rule("dialog.modal")["max-height"]).toBe("calc(100dvh - 2 * var(--s4))");
    expect(rule("dialog.modal[open]")).toMatchObject({ display: "flex", "flex-direction": "column" });
    expect(rule("dialog.modal[open] > .tab-panel")).toMatchObject({ flex: "1 1 auto", "min-height": "0", "overflow-y": "auto" });
  });

  it("keeps the tab bar on one line that scrolls sideways, the open tab marked by more than colour", () => {
    expect(rule(".tabs")).toMatchObject({ display: "flex", "overflow-x": "auto" });
    expect(rule(".tabs")["flex-wrap"]).toBeUndefined();
    expect(rule('.tabs > [role="tab"]')).toMatchObject({ flex: "none" });
    expect(rule('.tabs > [role="tab"][aria-selected="true"]')).toMatchObject({
      "border-bottom-color": "var(--accent)",
      "font-weight": "600",
    });
  });

  it("fills a phone's screen, sized by the visual viewport while the keyboard is up, Close pinned at the bottom", () => {
    const phone = rulesIn("(max-width: 600px)");
    expect(phone.get("dialog.modal")).toMatchObject({
      height: "var(--vv-height, 100dvh)",
      "max-height": "var(--vv-height, 100dvh)",
      width: "100%",
      margin: "0",
    });
    expect(phone.get("dialog.modal")!.padding).toContain("env(safe-area-inset-bottom)");
    expect(phone.get("dialog.modal[open] > .modal-actions")).toMatchObject({ "margin-top": "auto" });
    expect(phone.get('dialog.modal :is(input[type="text"], input[type="password"], input[type="number"], input[type="time"], select, textarea)')).toMatchObject({ "font-size": "16px" });
    expect(phone.get("dialog.modal :is(.actions, .account-actions)")).toMatchObject({ "flex-direction": "column" });
    expect(phone.get("dialog.modal :is(.actions, .account-actions) > button")).toMatchObject({ width: "100%" });
  });

  // A touch screen's key bar and compose box end the terminal's column, in the flow, so in a window fitted above
  // the on-screen keyboard they sit just above it; the key bar scrolls sideways when it doesn't fit, and the compose
  // box's 16px text keeps iOS from zooming in on it.
  it("keeps a touch screen's key bar and compose box at the foot of the terminal, the keys scrolling sideways", () => {
    expect(rule("section.terminal")).toMatchObject({ display: "flex", "flex-direction": "column" });
    expect(rule(".terminal-touch")).toMatchObject({ flex: "none" });
    expect(rule(".terminal-touch").position).toBeUndefined();
    expect(rule(".terminal-keys")).toMatchObject({ display: "flex", "overflow-x": "auto" });
    expect(rule(".terminal-keys")["flex-wrap"]).toBeUndefined();
    expect(rule(".terminal-keys > button")).toMatchObject({ flex: "none", "min-height": "44px" });
    expect(rule(".terminal-compose textarea")).toMatchObject({ "font-size": "16px" });
  });

  it("gives tabs, buttons and checkboxes a finger's height on a touch screen", () => {
    const touch = rulesIn("(pointer: coarse)");
    expect(touch.get('dialog.modal :is(button, a.button, [role="tab"]), dialog.modal .control > label')).toMatchObject({ "min-height": "44px" });
  });

  // A form's label lines up with its control's first line, not the middle of the control and its hint: the
  // row aligns on the first baseline, so the label's text sits on the input's or select's. On a phone the label
  // stacks above its control, as before.
  it("lines a field's label up with its control's first line, not its hint", () => {
    expect(rule(".field")).toMatchObject({ display: "grid", "align-items": "baseline" });
    expect(rulesIn("(max-width: 600px)").get("dialog.modal .field")).toMatchObject({ "grid-template-columns": "minmax(0, 1fr)" });
  });

  // On a phone a machine's line is two short rows, whose name gives way, so the list never scrolls sideways.
  it("lays a machine's line out in two rows on a phone, its name wrapping anywhere", () => {
    const phone = rulesIn("(max-width: 600px)");
    expect(phone.get("dialog.modal .machine-line")).toMatchObject({ "grid-template-columns": "minmax(0, 1fr) max-content 1em" });
    expect(phone.get("dialog.modal .machine-platform")).toMatchObject({ "grid-area": "2 / 1" });
    expect(rule(".machine-name")).toMatchObject({ "overflow-wrap": "anywhere" });
    expect(rule(".machine-line")).toMatchObject({ "white-space": "normal" });
  });

  it("wraps a long title or repo name on an Overview row at the panel's narrowest", () => {
    for (const part of [".overview-title", ".overview .win-row-meta"]) expect(rule(part)).toMatchObject({ "overflow-wrap": "anywhere" });
    expect(rule(".overview .win-row")).toMatchObject({ "grid-template-columns": "minmax(0, 1fr) auto auto", "white-space": "normal" });
  });

  it("spaces Settings' controls with the spacing scale only", () => {
    const flat = css.replace(/\/\*[\s\S]*?\*\//g, "");
    const settingsy = /modal|tab|worker|machine|tip-|remote-pending|passkeys|\.field|\.actions|danger|account-actions|fieldset\.plain/;
    const bad: string[] = [];
    for (const m of flat.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      const sel = m[1]!.trim();
      if (!settingsy.test(sel) || sel.startsWith("@")) continue;
      for (const d of m[2]!.split(";")) {
        const [prop, value] = [d.slice(0, d.indexOf(":")).trim(), d.slice(d.indexOf(":") + 1).trim()];
        if (!/^(margin|padding|gap|row-gap|column-gap)(-|$)/.test(prop)) continue;
        const rest = value.replace(/var\(--s\d\)|env\([^)]*\)|calc\(|max\(|\)|,|auto|\b0\b|\s/g, "").replace(/2\*/g, "");
        if (rest !== "") bad.push(`${sel} { ${prop}: ${value} }`);
      }
    }
    expect(bad).toEqual([]);
  });
});
