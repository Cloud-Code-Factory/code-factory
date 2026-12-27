import { useEffect, useState } from "react";
import type { Display } from "../generated/server";
import { reloadPage } from "../reload";
import { dropDisplayToken, takeDisplayToken } from "./displayToken";

export const POLL_MS = 5000; // between an answer, or a failure, and the next question
export const TIMEOUT_MS = 10_000;

// What the wall display knows: the Mac's last answer while it answers, else why there is none. lastAnswer is when it
// last did, by the Mac's clock and, for how long ago that is, this device's own running time.
export type Summary =
  | { kind: "loading" }
  | { kind: "no-link" } // opened without a display link
  | { kind: "refused" } // the display token no longer works: nothing more is asked
  | { kind: "ok"; data: Display }
  | { kind: "away"; why: "unreachable" | "blocked"; lastAnswer?: LastAnswer; now: number };

export interface LastAnswer {
  answeredAt: string;
  dimmed: boolean;
  at: number;
}

// useSummary asks the Mac for the summary again and again, and starts over when a new display link is opened in the
// same tab. An update of Code Factory changes the built page's name (Display.page): the page loads itself again then.
export function useSummary(): Summary {
  const [summary, setSummary] = useState<Summary>({ kind: "loading" });
  useEffect(() => {
    let stop = () => {};
    const start = () => {
      stop();
      stop = watch(takeDisplayToken(), setSummary);
    };
    const opened = () => {
      if (window.location.hash) start();
    };
    start();
    window.addEventListener("hashchange", opened);
    return () => {
      window.removeEventListener("hashchange", opened);
      stop();
    };
  }, []);
  return summary;
}

function watch(token: string | null, show: (s: Summary) => void): () => void {
  if (!token) {
    show({ kind: "no-link" });
    return () => {};
  }
  let timer: number | undefined;
  let stopped = false;
  let lastAnswer: LastAnswer | undefined;
  // The build this page is; empty when nothing filled it in, as in development.
  const page = document.querySelector<HTMLMetaElement>('meta[name="display-page"]')?.content;
  let ctl = new AbortController();

  const away = (why: "unreachable" | "blocked") => show({ kind: "away", why, lastAnswer, now: performance.now() });
  const ask = async () => {
    ctl = new AbortController();
    const timeout = window.setTimeout(() => ctl.abort(), TIMEOUT_MS);
    try {
      const res = await fetch("/api/display", { headers: { Authorization: `Bearer ${token}` }, cache: "no-store", signal: ctl.signal });
      const data = res.ok ? ((await res.json()) as Display) : null;
      if (stopped) return;
      if (res.status === 401) {
        stopped = true;
        dropDisplayToken(token);
        show({ kind: "refused" });
        return;
      }
      if (data) {
        if (page && data.page && data.page !== page) {
          stopped = true;
          reloadPage();
          return;
        }
        lastAnswer = { answeredAt: data.answeredAt, dimmed: data.dimmed, at: performance.now() };
        show({ kind: "ok", data });
      } else {
        away(res.status === 429 ? "blocked" : "unreachable");
      }
    } catch {
      if (stopped) return;
      away("unreachable");
    } finally {
      window.clearTimeout(timeout);
    }
    timer = window.setTimeout(() => void ask(), POLL_MS);
  };
  show({ kind: "loading" });
  void ask();
  return () => {
    stopped = true;
    window.clearTimeout(timer);
    ctl.abort();
  };
}
