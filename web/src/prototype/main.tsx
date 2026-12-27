// PROTOTYPE, throwaway: the real console with made-up data (site/shots) in place of the server. npm run prototype
import { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { scenes } from "../../../site/shots/scenes";
import { NOW } from "../../../site/shots/fixtures";
import type { Job, State } from "../api";
import { setVariant, useVariant, type Variant, VARIANTS } from "./variant";
import "../console.css";
import "./prototype.css";

const busy = scenes.find((s) => s.name === "console-busy")!;
let waits = 1;

function stateNow(): State {
  const s = structuredClone(busy.state);
  const min = (n: number) => new Date(NOW.getTime() - n * 60_000).toISOString();
  const on = (id: string, why: string, m: number, more: Partial<Job>) => {
    const j = s.jobs.find((x) => x.id === id)!;
    Object.assign(j, { waiting: why, waitKind: "flow", since: min(m), waitsOnYou: true, canMerge: true }, more);
    s.needsYou.push({ job: id, name: j.name, repo: j.repo, why, since: j.since, waitKind: "flow" });
  };
  if (waits === 0) {
    const j = s.jobs.find((x) => x.id === "j3")!;
    Object.assign(j, { status: "working", waiting: undefined, waitKind: undefined, waitsOnYou: false });
    s.needsYou = [];
  }
  if (waits === 3) {
    s.needsYou = s.needsYou.slice(0, 1);
    on("j1", "its pull request waits for your Merge click", 1, { status: "awaiting-merge", pr: 231, prUrl: "https://github.com/acme/storefront/pull/231" });
    on("j2", "check Test still fails after three fix rounds (timeout in search.test.ts?)", 0, { status: "merge-stuck", failed: true, pr: 66, prUrl: "https://github.com/acme/billing-api/pull/66" });
  }
  const shift = Date.now() - NOW.getTime();
  return JSON.parse(JSON.stringify(s).replace(/"(\d{4}-\d\d-\d\dT[\d:.]+Z)"/g, (_, t: string) => `"${new Date(Date.parse(t) + shift).toISOString()}"`)) as State;
}

const realFetch = window.fetch.bind(window);
window.fetch = async (input, init) => {
  const path = new URL(input instanceof Request ? input.url : String(input), window.location.href).pathname;
  if (!path.startsWith("/api/")) return realFetch(input, init);
  return Response.json(path === "/api/state" ? stateNow() : path === "/api/guide" ? { accounts: [], repos: [] } : {});
};
const RealSocket = window.WebSocket;
class FakeSocket extends EventTarget {
  static CONNECTING = 0; static OPEN = 1; static CLOSING = 2; static CLOSED = 3;
  readyState = 0; binaryType = "arraybuffer"; protocol = "code-factory.v1"; bufferedAmount = 0;
  onopen: ((e: Event) => void) | null = null; onmessage: ((e: MessageEvent) => void) | null = null;
  onclose: ((e: Event) => void) | null = null; onerror: ((e: Event) => void) | null = null;
  constructor(url: string) {
    super();
    const text = busy.terminals?.[new URL(url).searchParams.get("job") ?? ""] ?? "";
    setTimeout(() => {
      if (this.readyState === 3) return;
      this.readyState = 1;
      const o = new Event("open"); if (this.onopen) this.onopen(o); else this.dispatchEvent(o);
      const m = new MessageEvent("message", { data: new TextEncoder().encode(text).buffer }); if (this.onmessage) this.onmessage(m); else this.dispatchEvent(m);
    }, 50);
  }
  send() {}
  close() { this.readyState = 3; }
}
window.WebSocket = new Proxy(RealSocket, {
  construct: (T, [url, p]: [string, string[]]) => (String(url).includes("/api/term") ? (new FakeSocket(String(url)) as object) : new T(url, p)),
});
// The page asks for the state every 5 s; here faster, so the buttons below show at once.
const realInterval = window.setInterval.bind(window);
window.setInterval = ((f: TimerHandler, ms?: number, ...a: unknown[]) => realInterval(f, ms === 5000 ? 250 : ms, ...a)) as typeof window.setInterval;
localStorage.setItem("code-factory.token", "0".repeat(64));

function Switcher() {
  const v = useVariant();
  const [n, setN] = useState(waits);
  const [loop, setLoop] = useState(false);
  const pick = (x: number) => { waits = x; setN(x); };
  const keys = Object.keys(VARIANTS) as Variant[];
  const step = (d: number) => setVariant(keys[(keys.indexOf(v) + d + keys.length) % keys.length]!);
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest?.("input, textarea, select, [contenteditable]")) return;
      if (e.key === "ArrowLeft") step(-1);
      if (e.key === "ArrowRight") step(1);
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  });
  useEffect(() => {
    if (!loop) return;
    const t = realInterval(() => pick(waits === 0 ? 1 : waits === 1 ? 3 : 0), 2500);
    return () => clearInterval(t);
  }, [loop]);
  return (
    <div className="pn-switch">
      <button onClick={() => step(-1)}>←</button>
      <b>{v === "today" ? VARIANTS[v] : `${v}: ${VARIANTS[v]}`}</b>
      <button onClick={() => step(1)}>→</button>
      <span>Waiting:</span>
      {[0, 1, 3].map((x) => <button key={x} aria-pressed={n === x} onClick={() => { setLoop(false); pick(x); }}>{x}</button>)}
      <button aria-pressed={loop} onClick={() => setLoop(!loop)}>Loop</button>
    </div>
  );
}

const { App } = await import("../App");
createRoot(document.getElementById("root")!).render(<><App /><Switcher /></>);
