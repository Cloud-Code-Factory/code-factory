import { useSyncExternalStore } from "react";

// Where the page is: the desktop (#/), one window full window (#/job/<key>: a job's id, or a blank terminal's term:<id>), the Settings modal open over the
// desktop (#/settings/<tab>, one of its tabs), or the getting-started guide in place of the console (#/guide). A hash, so
// Back leaves full window and Settings, and a reload keeps them. After the console's hash.ts (SOURCE.md), written fresh.

export function parseFull(hash: string): string | null {
  const m = /^#\/job\/(.+)$/.exec(hash);
  if (!m?.[1]) return null;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return null;
  }
}

const fullRoute = (id: string) => `#/job/${encodeURIComponent(id)}`;

// What a phone's window full screen has in its history entry: fromList says the tab it was opened from is the entry
// behind it, and fromOverview that this tab is Overview, not Windows.
type FullEntry = { fromList?: boolean; fromOverview?: boolean } | null;
const entry = () => window.history.state as FullEntry;

// goFull puts a window full window. from marks the new history entry as opened from a phone's tab, Windows or Overview,
// so leaving it (leaveFull) steps Back to that tab rather than adding an entry. Already there, no entry is
// added, so none is marked: Back from it would leave the page.
export function goFull(id: string, from?: "windows" | "overview"): void {
  const route = fullRoute(id);
  if (window.location.hash === route) return;
  window.location.hash = route;
  if (from) window.history.replaceState(from === "overview" ? { fromList: true, fromOverview: true } : { fromList: true }, "");
}

// behindFull is the tab behind the window a phone has full screen: Overview when it was opened there, else Windows (one
// opened from Repos, or by its address, as a push notification's tap does).
export const behindFull = (): "windows" | "overview" => (entry()?.fromOverview ? "overview" : "windows");

// leaveFull is a phone's back chevron: Back to the tab behind the window, as the browser's Back and the OS
// gesture do, or to the Windows list anew when nothing is behind it (the window reached some other way).
export function leaveFull(): void {
  if (entry()?.fromList) window.history.back();
  else goDesktop();
}

// putListBehind is for a page loaded on a phone at a window's route (a reload, a push notification's tap): the
// Windows list goes in the history behind it, so Back lands on the list rather than off the page. Once: run again
// (React's StrictMode runs a state initializer twice) it finds the list already behind and adds nothing.
// A window opened from Overview has Windows behind it once the page has loaded again.
export function putListBehind(): void {
  if (parseFull(window.location.hash) === null) return;
  if (entry()?.fromList) {
    if (entry()?.fromOverview) window.history.replaceState({ fromList: true }, "");
    return;
  }
  const route = window.location.hash;
  window.history.replaceState(null, "", "#/");
  window.history.pushState({ fromList: true }, "", route);
}

// goDesktop goes to the desktop (a phone's tabs). replace swaps the current entry rather than adding one:
// for a route that names a window that's gone, so Back doesn't land on it again.
export function goDesktop(replace = false): void {
  if (!replace) {
    window.location.hash = "#/";
    return;
  }
  window.history.replaceState(null, "", "#/");
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

// SettingsTab is one of the Settings modal's tabs, in their order; its route is #/settings/<tab>. remote, cloud and
// workers are the menu bar's and the site's links, so their slugs stay. Settings leaves cloud out where there is no
// Cloud tab, and wall-display on a remote device, and opens the first in its place.
export const SETTINGS_TABS = ["accounts", "repos", "workers", "remote", "wall-display", "cloud"] as const;
export type SettingsTab = (typeof SETTINGS_TABS)[number];

// parseSettings is the Settings tab the address opens, or null when Settings is shut: #/settings and an unknown tab
// (#/settings/foo) open the first, Accounts. #/settings/workers/mac is Workers, with the Mac's details open.
export function parseSettings(hash: string): SettingsTab | null {
  if (opensTheMac(hash)) return "workers";
  const m = /^#\/settings(?:\/([^/]*))?$/.exec(hash);
  if (!m) return null;
  return SETTINGS_TABS.find((t) => t === m[1]) ?? SETTINGS_TABS[0];
}

// MAC_DETAILS is the route to the Mac's details in Settings' Workers: the getting-started guide and a repo's Where jobs run
// link to it.
export const MAC_DETAILS = "#/settings/workers/mac";

// showMacDetails opens the Mac's details: in place when Settings is open already, as its tabs open.
export function showMacDetails(): void {
  if (parseSettings(window.location.hash) === null) window.location.hash = MAC_DETAILS;
  else replaceHash(MAC_DETAILS);
}

export const opensTheMac = (hash: string) => hash === MAC_DETAILS;

// settingsTabId is the id of tab's button in the tab bar.
export const settingsTabId = (tab: SettingsTab) => `settings-tab-${tab}`;

// goSettings opens Settings, at tab when one is given (the first tab when not).
export function goSettings(tab?: SettingsTab): void {
  window.location.hash = tab ? `#/settings/${tab}` : "#/settings";
}

// selectSettingsTab moves open Settings to tab in place: the address changes without a new history entry, so Back
// closes Settings rather than stepping back through its tabs.
export function selectSettingsTab(tab: SettingsTab): void {
  replaceHash(`#/settings/${tab}`);
}

function replaceHash(hash: string): void {
  window.history.replaceState(window.history.state, "", hash);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

// Back fires popstate, and hashchange as the fragment changes; both are listened to, as either can come first.
const subscribe = (cb: () => void) => {
  window.addEventListener("hashchange", cb);
  window.addEventListener("popstate", cb);
  return () => {
    window.removeEventListener("hashchange", cb);
    window.removeEventListener("popstate", cb);
  };
};

const useHash = () => useSyncExternalStore(subscribe, () => window.location.hash);

// useFull is the job the address puts full window, or null.
export function useFull(): string | null {
  return parseFull(useHash());
}

// useSettingsTab is the Settings tab the address opens, or null when Settings is shut.
export function useSettingsTab(): SettingsTab | null {
  return parseSettings(useHash());
}

// useGuide says whether the address opens the getting-started guide.
export function useGuide(): boolean {
  return useHash() === "#/guide";
}
