import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { Readiness } from "./api";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { remote as remoteOf, state, worker } from "./test/builders";

const noRepos = state({ accounts: [] });
const ready: Readiness = { status: "ready", os: "linux", arch: "amd64", cpus: 8, checked: "2026-12-18T12:00:00Z" };
const alice = { login: "alice", id: 1234, relay: false, workers: true, workerLimit: 2 };

beforeEach(() => window.localStorage.clear());
afterEach(() => vi.useRealTimers());

async function openAt(page: "workers" | "cloud", name: string) {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/${page}`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).findByRole("region", { name });
}

async function card(section: HTMLElement, alias: string) {
  return within(await within(section).findByRole("list", { name: "Machines" })).getByRole("listitem", { name: alias });
}

// openCard is card with the machine's details open.
async function openCard(section: HTMLElement, alias: string) {
  const row = await card(section, alias);
  fireEvent.click(within(row).getByRole("button", { name: new RegExp(`^${alias}`) }));
  return row;
}

// Spend cap and availability of cloud workers: usage on each cloud worker's line, the total and the cap in the
// Cloud tab with a link to the account page, and why an unavailable cloud worker takes no job.
describe("Cloud worker spend", () => {
  it("shows a cloud worker's usage this month on its card", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    api.workers.workers = [worker({ alias: "forge", cloud: true, readiness: ready, usageCents: 1234 }), worker({ alias: "mini", readiness: ready })];
    const section = await openAt("workers", "Workers");
    expect(await card(section, "forge")).toHaveTextContent("$12.34 this month");
    expect(await card(section, "mini")).not.toHaveTextContent("this month");
  });

  it("says on the card that the spend cap was reached", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    api.workers.workers = [
      worker({ alias: "forge", cloud: true, readiness: ready, usageCents: 5000,
        unavailable: "your spend cap for cloud workers is reached this month: running jobs finish, and no new one starts until you raise it on your account page" }),
    ];
    const section = await openAt("workers", "Workers");
    const forge = await openCard(section, "forge");
    expect(within(forge).getByRole("note")).toHaveTextContent("Takes no jobs: your spend cap for cloud workers is reached");
  });

  it("says on the card when this Mac is signed out, and on a remote device shows the status but no usage", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.workers = { ...api.workers, canEdit: false,
      workers: [worker({ alias: "forge", cloud: true, readiness: ready, unavailable: "this Mac is signed out of Code Factory Cloud" })] };
    const section = await openAt("workers", "Workers");
    const forge = await openCard(section, "forge");
    expect(within(forge).getByRole("note")).toHaveTextContent("signed out of Code Factory Cloud");
    expect(forge).not.toHaveTextContent("this month");
  });

  it("shows the total, the spend cap and the account page where the cap is changed", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: { ...alice, usageCents: 1234, spendCapCents: 5000 }, accountPage: api.cloud.accountPage };
    const section = await openAt("cloud", "Code Factory Cloud");
    expect(await within(section).findByText("$12.34 of $50.00 spend cap this month")).toBeInTheDocument();
    expect(within(section).queryByRole("alert")).not.toBeInTheDocument();
    expect(within(section).getByRole("link", { name: "Your account" })).toHaveAttribute("href", "https://cloud.example.net/account");
  });

  it("shows the total alone without a spend cap", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: { ...alice, usageCents: 114 }, accountPage: api.cloud.accountPage };
    const section = await openAt("cloud", "Code Factory Cloud");
    expect(await within(section).findByText("$1.14 this month")).toBeInTheDocument();
    expect(section).not.toHaveTextContent("spend cap");
  });

  it("says when the spend cap is reached", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: { ...alice, usageCents: 5000, spendCapCents: 5000, spendCapReached: true }, accountPage: api.cloud.accountPage };
    const section = await openAt("cloud", "Code Factory Cloud");
    expect(await within(section).findByRole("alert")).toHaveTextContent("spend cap is reached");
  });

  it("reads the usage again while Settings is open", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    api.workers.workers = [worker({ alias: "forge", cloud: true, readiness: ready, usageCents: 100 })];
    const section = await openAt("workers", "Workers");
    expect(await card(section, "forge")).toHaveTextContent("$1.00 this month");
    api.workers = { ...api.workers, workers: [worker({ alias: "forge", cloud: true, readiness: ready, usageCents: 250 })] };
    await act(async () => {
      await vi.advanceTimersByTimeAsync(31_000);
    });
    expect(await card(section, "forge")).toHaveTextContent("$2.50 this month");
  });
});
