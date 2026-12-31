import { useEffect, useState } from "react";
import type { Display } from "../generated/server";
import { dropDisplayToken, takeDisplayToken } from "./displayToken";
import { fetchPage, pageName, showPage } from "./newPage";

export const POLL_MS = 5000; // between an answer, or a failure, and the next question
const TIMEOUT_MS = 30_000; // a slow Mac's late answer still counts
const TICK_MS = 1000; // how often what is shown is looked at again

// How long the Mac may go without answering, whatever its requests came to, before the page says how old its data is,
// and before it says that the Mac can't be reached.
const OLD_MS = 15_000;
const AWAY_MS = 75_000;

// What the wall display knows: the Mac's last answer until it is AWAY_MS old, with its age in seconds once it is over
// OLD_MS, else why there is none. lastAnswer is when it last did, by the Mac's clock and, for how long ago that is, this
// device's own running time.
export type Summary =
  | { kind: "loading" }
  | { kind: "no-link" } // opened without a display link
  | { kind: "refused" } // the display token no longer works: nothing more is asked
  | { kind: "ok"; data: Display; age?: number; updating?: boolean } // updating: the Mac answers, but its new page isn't here yet
  | { kind: "away"; why: "unreachable" | "blocked"; lastAnswer?: LastAnswer; now: number };

export interface LastAnswer {
  data: Display;
  at: number;
}

// useSummary asks the Mac for the summary again and again, and starts over when a new display link is opened in the
// same tab. An update of Code Factory changes the built page's name (Display.page): the new page takes this one's
// place then (newPage.ts).
export function useSummary(): Summary {
  const [summary, setSummary] = useState<Summary>({ kind: "loading" });
  useEffect(() => {
    let stop = () => {};
    const start = () => {
      stop();
      stop = watch(takeDisplayToken(), setSummary, (html) => {
        leave();
        showPage(html);
      });
    };
    const opened = () => {
      if (window.location.hash) start();
    };
    const leave = () => {
      window.removeEventListener("hashchange", opened);
      stop();
    };
    start();
    window.addEventListener("hashchange", opened);
    return leave;
  }, []);
  return summary;
}

// watch asks with token and shows what comes of it, until the function it returns is called. replace gets another
// version's page once there is one.
function watch(token: string | null, show: (s: Summary) => void, replace: (html: string) => void): () => void {
  if (!token) {
    show({ kind: "no-link" });
    return () => {};
  }
  let timer: number | undefined;
  let stopped = false;
  const opened = performance.now();
  let lastAnswer: LastAnswer | undefined;
  let fresh: Summary | undefined; // lastAnswer's while it isn't old: the same object, so a tick renders nothing
  let blockedAt: number | undefined; // when the Mac last said that this address is blocked, if nothing came after it
  let updatingAt: number | undefined; // when the Mac last answered with another version's summary, if none of this one's came after it
  const page = pageName(document);
  let ctl = new AbortController();

  // current is what to show now. It goes by the clock alone: a request that fails changes nothing.
  const current = (): Summary => {
    const now = performance.now();
    if (blockedAt !== undefined && now - blockedAt < AWAY_MS) return { kind: "away", why: "blocked", lastAnswer, now };
    const age = now - (lastAnswer?.at ?? opened);
    const updating = updatingAt !== undefined && now - updatingAt < AWAY_MS;
    if (age >= AWAY_MS && !updating) return { kind: "away", why: "unreachable", lastAnswer, now };
    if (!lastAnswer || !fresh) return { kind: "loading" };
    return age > OLD_MS ? { kind: "ok", data: lastAnswer.data, age: Math.floor(age / 1000), updating } : fresh;
  };
  const tick = window.setInterval(() => show(current()), TICK_MS);
  const stop = () => {
    stopped = true;
    window.clearInterval(tick);
  };
  const ask = async () => {
    ctl = new AbortController();
    const timeout = window.setTimeout(() => ctl.abort(), TIMEOUT_MS);
    try {
      const res = await fetch("/api/display", { headers: { Authorization: `Bearer ${token}` }, cache: "no-store", signal: ctl.signal });
      const data = res.ok ? ((await res.json()) as Display) : null;
      if (stopped) return;
      if (res.status === 401) {
        stop();
        dropDisplayToken(token);
        show({ kind: "refused" });
        return;
      }
      if (data && page && data.page && data.page !== page) {
        // Another version's summary may not be one this page can show: what it has stays up until the new page is here.
        updatingAt = performance.now();
        blockedAt = undefined;
        const html = await fetchPage(ctl.signal, data.page);
        if (stopped) return;
        if (html) return replace(html);
      } else if (data) {
        lastAnswer = { data, at: performance.now() };
        fresh = { kind: "ok", data };
        updatingAt = undefined;
        blockedAt = undefined;
        show(fresh);
      } else if (res.status === 429) {
        blockedAt = performance.now();
        show(current());
      }
    } catch {
      if (stopped) return;
    } finally {
      window.clearTimeout(timeout);
    }
    timer = window.setTimeout(() => void ask(), POLL_MS);
  };
  show({ kind: "loading" });
  void ask();
  return () => {
    stop();
    window.clearTimeout(timer);
    ctl.abort();
  };
}
