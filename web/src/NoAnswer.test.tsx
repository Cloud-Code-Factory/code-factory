import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import * as reloading from "./reload";
import { remote as remoteOf, repo } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { page } from "./token";
import { browserPush } from "./webPush";
import { repoCard } from "./test/views";

// What the console shows when Code Factory isn't running, or can't be reached: a message in place of the browser's
// error. ServiceWorker.test.ts has the same message for a console opened meanwhile.
const widgets = repo("acme/widgets");
const MAC = "Code Factory isn't running. Open it from Applications to continue.";
const REMOTE = "Can't reach Code Factory";

beforeEach(() => {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  vi.useFakeTimers({ shouldAdvanceTime: true });
});
afterEach(() => vi.useRealTimers());

const tick = (ms = 5000) => act(() => vi.advanceTimersByTimeAsync(ms));
const console_ = () => repoCard("acme/widgets");

// answering puts what stops the answers in front of the fake API; back takes it away again.
function answering(instead: (init?: RequestInit) => Promise<Response>) {
  const real = globalThis.fetch;
  vi.stubGlobal("fetch", (_: unknown, init?: RequestInit) => instead(init));
  return { back: () => vi.stubGlobal("fetch", real) };
}
const stopped = () => answering(() => Promise.reject(new TypeError("Failed to fetch")));
const html = (status: number) => async () => new Response("<h1>Bad gateway</h1>", { status, headers: { "Content-Type": "text/html" } });

describe("an open console when Code Factory stops", () => {
  it("says so on the Mac, with no error, and comes back by itself at the same route", async () => {
    installFakeApi({ repos: [widgets] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    await console_();
    const { back } = stopped();
    await tick();
    expect(screen.getByRole("status")).toHaveTextContent(MAC);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent(/Failed to fetch|TypeError/);
    expect(window.location.hash).toBe("#/settings/repos");
    back();
    await tick();
    await console_();
    expect(screen.queryByText(MAC)).not.toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
  });

  it("says on another device that it can't be reached, without claiming why", async () => {
    vi.spyOn(page, "hostname").mockReturnValue("cf.example.net");
    installFakeApi({ repos: [widgets] });
    render(<App />);
    await console_();
    stopped();
    await tick();
    const message = screen.getByRole("status");
    expect(message).toHaveTextContent(REMOTE);
    expect(message).toHaveTextContent("The Mac may be asleep or offline, Code Factory may not be running there, or this device may be offline.");
    expect(message).not.toHaveTextContent(/Applications/);
  });

  it.each([502, 503, 504, 520, 522, 530])("counts a gateway's own %i as no answer", async (status) => {
    vi.spyOn(page, "hostname").mockReturnValue("cf.example.net");
    installFakeApi({ repos: [widgets] });
    answering(html(status));
    render(<App />);
    expect(await screen.findByText(REMOTE)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows an error Code Factory answers with in its own words, a gateway's status included", async () => {
    installFakeApi({ repos: [widgets] }).fail = { status: 502, error: "disk full" };
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
    expect(screen.queryByText(MAC)).not.toBeInTheDocument();
  });

  it("says so when the answer breaks off partway", async () => {
    installFakeApi({ repos: [widgets] });
    answering(async () => new Response(new ReadableStream({ start: (c) => c.error(new TypeError("network error")) })));
    render(<App />);
    expect(await screen.findByText(MAC)).toBeInTheDocument();
  });

  it("says so when a read never ends, as with a Mac that fell asleep", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    await console_();
    const { back } = answering(() => new Promise(() => {}));
    await tick(20_000);
    expect(screen.queryByText(MAC)).not.toBeInTheDocument(); // a slow connection's answer may still come
    await tick(20_000);
    expect(screen.getByText(MAC)).toBeInTheDocument();
    back();
    await tick();
    await console_();
  });

  it("adds no error beside the message when a button is clicked meanwhile", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    const panel = await console_();
    stopped();
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(await screen.findByText(MAC)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("keeps the console while an update restarts Code Factory, and says so only once that took too long", async () => {
    installFakeApi({
      repos: [widgets],
      update: { current: "v0.1.0", latest: "v0.2.0", newer: true, updatable: true, command: "", upgrade: { state: "restarting" } },
    });
    render(<App />);
    const panel = await console_();
    stopped();
    await tick(60_000);
    expect(panel).toBeInTheDocument();
    expect(screen.queryByText(MAC)).not.toBeInTheDocument();
    await tick(90_000);
    expect(screen.getByText(MAC)).toBeInTheDocument();
  });

  it("says a click got no answer when Code Factory is there again by the next read", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    const panel = await console_();
    const real = globalThis.fetch;
    vi.stubGlobal("fetch", (input: RequestInfo, init?: RequestInit) =>
      init?.method === "POST" ? Promise.reject(new TypeError("Failed to fetch")) : real(input, init),
    );
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Code Factory didn't answer");
    expect(screen.getByRole("alert")).not.toHaveTextContent(/Failed to fetch/);
  });

  it("doesn't say a click got no answer once Code Factory is back from being stopped", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    const panel = await console_();
    const real = globalThis.fetch;
    stopped();
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(await screen.findByText(MAC)).toBeInTheDocument();
    vi.stubGlobal("fetch", real);
    await tick(6_000);
    await console_();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("takes the installed app's splash screen down", async () => {
    document.body.insertAdjacentHTML("afterbegin", '<div id="splash" aria-hidden="true"></div>');
    vi.spyOn(browserPush, "standalone").mockReturnValue(true);
    installFakeApi({ repos: [widgets] });
    stopped();
    render(<App />);
    expect(await screen.findByText(MAC)).toBeInTheDocument();
    expect(document.getElementById("splash")).toBeNull();
  });
});

describe("Refresh, in an open console's message", () => {
  const button = () => within(document.querySelector<HTMLElement>(".no-answer")!).getByRole("button");
  const STILL = "Still no answer.";

  it.each([
    ["the Mac", "127.0.0.1", MAC],
    ["another device", "cf.example.net", REMOTE],
  ])("is there on %s, with the word that the page checks by itself", async (_, hostname, words) => {
    vi.spyOn(page, "hostname").mockReturnValue(hostname);
    installFakeApi({ repos: [widgets] });
    stopped();
    render(<App />);
    expect(await screen.findByText(words)).toBeInTheDocument();
    expect(screen.getByText("This page checks again every few seconds.")).toBeInTheDocument();
    expect(button()).toHaveTextContent(/^Refresh$/);
    expect(screen.queryByText(STILL)).not.toBeInTheDocument();
  });

  it("reads the state at once and brings the console back at the same route, without reloading", async () => {
    installFakeApi({ repos: [widgets] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    const reload = vi.spyOn(reloading, "reloadPage").mockImplementation(() => {});
    render(<App />);
    await console_();
    const { back } = stopped();
    await tick();
    back();
    fireEvent.click(button());
    await tick(100); // sooner than the next automatic check, and than the half second
    expect(screen.queryByText(MAC)).not.toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
    expect(window.location.hash).toBe("#/settings/repos");
    expect(reload).not.toHaveBeenCalled();
  });

  it("says Checking… for half a second though refused at once, then that there is still no answer, until the next click", async () => {
    installFakeApi({ repos: [widgets] });
    stopped();
    render(<App />);
    await screen.findByText(MAC);
    fireEvent.click(button());
    await tick(400);
    expect(button()).toBeDisabled();
    expect(button()).toHaveTextContent(/^Checking…$/);
    expect(screen.queryByText(STILL)).not.toBeInTheDocument();
    await tick(200);
    expect(button()).toBeEnabled();
    expect(button()).toHaveTextContent(/^Refresh$/);
    expect(screen.getByText(STILL)).toBeInTheDocument();
    fireEvent.click(button());
    expect(screen.queryByText(STILL)).not.toBeInTheDocument();
    await tick(600);
    expect(screen.getByText(STILL)).toBeInTheDocument();
  });

  it("stays as it is through the automatic checks", async () => {
    installFakeApi({ repos: [widgets] });
    let reads = 0;
    answering(() => {
      reads++;
      return Promise.reject(new TypeError("Failed to fetch"));
    });
    render(<App />);
    await screen.findByText(MAC);
    const before = reads;
    for (let i = 0; i < 60; i++) {
      await tick(200);
      expect(button()).toBeEnabled();
      expect(button()).toHaveTextContent(/^Refresh$/);
      expect(screen.queryByText(STILL)).not.toBeInTheDocument();
    }
    expect(reads).toBeGreaterThan(before);
  });
});

describe("the service worker's registration", () => {
  const onLevel = async (remote: ReturnType<typeof remoteOf>) => {
    installFakeApi({ repos: [widgets], remote });
    vi.spyOn(browserPush, "canRegister").mockReturnValue(true);
    vi.spyOn(browserPush, "canPush").mockReturnValue(false); // Safari on an iPhone, in a tab: a worker, and no push
    const register = vi.spyOn(browserPush, "register").mockResolvedValue();
    const subscribe = vi.spyOn(browserPush, "subscribe");
    render(<App />);
    await console_();
    return { register, subscribe };
  };

  it("happens on the Mac's own console, without asking to notify", async () => {
    const { register, subscribe } = await onLevel(remoteOf({}));
    await waitFor(() => expect(register).toHaveBeenCalled());
    expect(subscribe).not.toHaveBeenCalled();
  });

  it("happens at the Internet level, in a browser that can't push too", async () => {
    const { register } = await onLevel(remoteOf({ level: "Internet", remote: true, push: true }));
    await waitFor(() => expect(register).toHaveBeenCalled());
  });

  it("doesn't happen at the LAN level", async () => {
    const { register } = await onLevel(remoteOf({ level: "LAN", remote: true }));
    expect(register).not.toHaveBeenCalled();
  });
});
