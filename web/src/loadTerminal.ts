import type { LiveTerminal } from "./LiveTerminal";

// The live terminal's code (xterm, its addons and its CSS), nearly half of the console's: a file of its own, which
// the page downloads once, when a terminal first opens.
type Live = typeof LiveTerminal;
let live: Live | null = null;
let loading: Promise<Live> | null = null;

// loadedTerminal is the live terminal once its code is here, for a later one to show at once; null before.
export const loadedTerminal = (): Live | null => live;

// loadTerminal downloads the live terminal's code, once for the page. A failure is kept too, as only loading the page
// again recovers from every one: a page left open across an update asks for a file the new server doesn't have, a
// browser may remember a module that failed to load, and Vite doesn't ask again for a stylesheet that did.
export function loadTerminal(): Promise<Live> {
  loading ??= import("./LiveTerminal").then((m) => (live = m.LiveTerminal));
  return loading;
}
