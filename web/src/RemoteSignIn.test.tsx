import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Readiness, RemoteStatus } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account, remote as remoteOf, worker, workers } from "./test/builders";

// A remote device signs an account in only with the live terminal allowed (ADR 0009): without it, an account that
// needs a sign-in, here or on a worker, shows no Sign in, and a line says where to do it.

const ended = account({
  name: "work",
  configDir: "/Users/me/.claude-work",
  loggedIn: false,
  loginEnded: "the work account isn't signed in: use Sign in beside it in the console, and Auto resumes by itself",
  signIn: "the work account isn't signed in: use Sign in beside it in the console, and Auto resumes by itself",
});

const signIn = "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'";
const signedOut: Readiness = {
  status: "not-ready",
  missing: ["claude sign-in for the work account (~/.claude-work on cf-linux)"],
  accounts: [
    { name: "", dir: "~/.claude", signedIn: true },
    { name: "work", dir: "~/.claude-work", signedIn: false, signIn },
  ],
  os: "linux",
  arch: "arm64",
  cpus: 4,
  checked: "2026-12-18T12:00:00Z",
};

const tablet: RemoteStatus = remoteOf({ level: "LAN", remote: true, terminal: false });
const tabletWithTerminal: RemoteStatus = remoteOf({ level: "LAN", remote: true });
const ELSEWHERE = /Sign in on the Mac, the computer that runs Code Factory, or allow the live terminal for other devices/;

function openAt(route: string, remote: RemoteStatus) {
  const api = installFakeApi({ repos: [], accounts: [ended], remote });
  api.workers = workers({ canEdit: false, workers: [worker({ alias: "cf-linux", readiness: signedOut })] });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&${route}`);
  render(<App />);
}

async function accountItem(): Promise<HTMLElement> {
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).findByRole("listitem", { name: "work" });
}

async function workerLine(): Promise<HTMLElement> {
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  fireEvent.click(await within(dialog).findByRole("button", { name: /^cf-linux/ }));
  return within(dialog).findByRole("group", { name: "Sign in the work account on cf-linux" });
}

describe("Sign in on a remote device", () => {
  it("without the live terminal, offers no Sign in for an account here, and says where to sign in", async () => {
    openAt("/settings", tablet);
    const work = await accountItem();
    expect(work).toHaveTextContent("isn't signed in");
    expect(within(work).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    expect(within(work).getByText(ELSEWHERE)).toBeInTheDocument();
  });

  it("without the live terminal, offers no Sign in for an account on a worker, and says where to sign in", async () => {
    openAt("/settings/workers", tablet);
    const line = await workerLine();
    expect(within(line).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    expect(within(line).getByText(ELSEWHERE)).toBeInTheDocument();
    expect(within(line).getByText(signIn)).toBeInTheDocument();
  });

  it("with the live terminal allowed, offers Sign in here and on a worker as on the Mac", async () => {
    openAt("/settings", tabletWithTerminal);
    const work = await accountItem();
    expect(within(work).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(work).queryByText(ELSEWHERE)).not.toBeInTheDocument();
  });

  it("with the live terminal allowed, offers Sign in on a worker", async () => {
    openAt("/settings/workers", tabletWithTerminal);
    const line = await workerLine();
    expect(within(line).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(line).queryByText(ELSEWHERE)).not.toBeInTheDocument();
  });
});
