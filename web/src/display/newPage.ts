import { reloadPage } from "../reload";

// The wall display puts another version's page in its own place without a navigation. On a Raspberry Pi with no mouse,
// Chromium shows the pointer after any navigation, a reload included, and doesn't apply the new page's cursor: none
// while the pointer stays still (#356). A document written in place keeps it hidden.

export const START_MS = 10_000; // how long the new page has to show something
const RETRY_MS = 5000;
const TIMEOUT_MS = 30_000;

// pageName is the build that doc is; empty when nothing filled it in, as in development.
export function pageName(doc: Document): string {
  return doc.querySelector<HTMLMetaElement>('meta[name="display-page"]')?.content ?? "";
}

// fetchPage is the display page the Mac serves now, ready for showPage; null when it isn't a good one, or isn't the
// build called name, where one is given. The files it loads are fetched first, into the browser's cache, as a page
// without its script would be empty.
export async function fetchPage(signal: AbortSignal, name?: string): Promise<string | null> {
  const res = await fetch("/display", { cache: "no-store", signal });
  if (!res.ok) return null;
  const doc = new DOMParser().parseFromString(await res.text(), "text/html");
  const scripts = [...doc.querySelectorAll<HTMLScriptElement>('script[type="module"][src]')];
  const found = pageName(doc);
  if (!found || (name && found !== name) || scripts.length === 0) return null;
  // This window stays, and it never runs a module it has run again: an address of its own makes the script a new one,
  // also when only the stylesheet changed.
  for (const s of scripts) s.setAttribute("src", `${s.getAttribute("src")}?at=${Date.now()}`);
  const files = [
    ...scripts.map((s) => s.getAttribute("src")!),
    ...[...doc.querySelectorAll('link[rel="stylesheet"], link[rel="modulepreload"]')].map((l) => l.getAttribute("href")!),
  ];
  const loaded = await Promise.all(
    files.map(async (file) => {
      const r = await fetch(file, { signal });
      await r.blob();
      return r.ok;
    }),
  );
  return loaded.every(Boolean) ? `<!doctype html>${doc.documentElement.outerHTML}` : null;
}

// showPage writes html, from fetchPage, over this page. This page's timers and requests go on unless they were stopped.
export function showPage(html: string): void {
  window.setTimeout(() => void recover(), START_MS);
  document.open();
  document.write(html);
  document.close();
}

// recover loads the page the plain way when the one written in place shows nothing, once the Mac serves a good one: a
// reload while it doesn't answer would end on the browser's own error page, for good.
async function recover(): Promise<void> {
  if (document.getElementById("root")?.hasChildNodes()) return;
  const page = await fetchPage(AbortSignal.timeout(TIMEOUT_MS)).catch(() => null);
  if (page) return reloadPage();
  window.setTimeout(() => void recover(), RETRY_MS);
}
