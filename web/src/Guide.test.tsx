import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account, remote, repo } from "./test/builders";
import { clickFinish, typeName } from "./test/wizard";
import { repoCard } from "./test/views";

const accounts: Account[] = [
  account({ checked: false, loggedIn: false }),
  account({ name: "work", configDir: "/Users/me/.claude-work", checked: false, loggedIn: false }),
];

const labels = { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" };
const gears: RepoState = repo("acme/gears", { folder: "/code/gears", labels, queue: [], missingLabels: [] });
const widgets: RepoState = repo("acme/widgets", {
  folder: "/code/widgets",
  labels,
  queue: [],
  missingLabels: [{ role: "inProgress", name: "in-progress" }],
});

// openLink opens code-factory's link, with a route after the token as the menu bar's links carry one.
function openLink(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
}

async function guide() {
  return screen.findByRole("region", { name: "Getting started" });
}

function item(g: HTMLElement, name: string) {
  return within(g).getByRole("listitem", { name });
}

// expectDocsLink finds the docs link by its text and checks its address and that it opens in a new tab.
function expectDocsLink(container: HTMLElement, name: string, href: string) {
  const link = within(container).getByRole("link", { name });
  expect(link).toHaveAttribute("href", href);
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  return link;
}

describe("The getting-started guide", () => {
  it("shows after Finish setup instead of the console, and Go to the console marks it seen", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: accounts.slice(0, 1), guideSeen: false });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);

    await guide();
    expect(screen.queryByRole("complementary", { name: "Side panel" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Go to the console" }));
    expect(await repoCard("acme/gears")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Getting started" })).not.toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/guide/seen", token: FAKE_TOKEN, body: {} });
    expect(api.state.guideSeen).toBe(true);
  });

  it("leads a new operator with no repos to Overview, whose button turns the panel to Repos", async () => {
    installFakeApi({ repos: [], accounts: accounts.slice(0, 1), guideSeen: false });
    openLink();
    render(<App />);
    fireEvent.click(within(await guide()).getByRole("button", { name: "Go to the console" }));
    const overview = await screen.findByRole("region", { name: "Overview" });
    expect(overview).toHaveTextContent("No repos yet.");
    fireEvent.click(within(overview).getByRole("button", { name: "Go to Repos" }));
    expect(screen.queryByRole("region", { name: "Overview" })).not.toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Repos" })).getByRole("button", { name: "Add repo" })).toBeVisible();
  });

  it("offers a test of the Mac, marked optional and never as left undone, which opens the Mac's details", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const test = await within(await guide()).findByRole("listitem", { name: "Test this Mac" });
    expect(test).toHaveTextContent("(optional)");
    expect(test).not.toHaveTextContent("○");
    const link = within(test).getByRole("link", { name: "Open the Mac's details" });
    expect(link).toHaveAttribute("href", "#/settings/workers/mac");
    window.location.hash = "#/settings/workers/mac";
    expect(await screen.findByRole("region", { name: "Capacity test on the Mac" })).toBeVisible();
  });

  it("offers a remote device no test of the Mac", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true, remote: remote({ remote: true }) });
    openLink("/guide");
    render(<App />);
    await within(await guide()).findByRole("listitem", { name: "acme/gears labels on GitHub" });
    expect(within(await guide()).queryByRole("listitem", { name: "Test this Mac" })).not.toBeInTheDocument();
  });

  it("links Matt Pocock's skills to aihero.dev, in a new tab", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const link = within(await guide()).getByRole("link", { name: "Matt Pocock's skills" });
    expect(link).toHaveAttribute("href", "https://www.aihero.dev");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noreferrer");
  });

  it("isn't shown once seen: the console opens directly", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink();
    render(<App />);
    expect(await repoCard("acme/gears")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Getting started" })).not.toBeInTheDocument();
  });

  it("shows the header's link as a ? icon named Guide, with no text, right before the Settings gear", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink();
    render(<App />);
    await repoCard("acme/gears");

    const header = within(screen.getByRole("banner"));
    const link = header.getByRole("link", { name: "Guide" });
    expect(link).toHaveAttribute("href", "#/guide");
    expect(link).toHaveAttribute("title", "Guide");
    expect(link).toHaveClass("icon-button");
    expect(link.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(link).toHaveTextContent(/^$/);
    expect(link.nextElementSibling).toBe(header.getByRole("button", { name: "Settings" }));
  });

  it("has no link in the header until a config is loaded", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: accounts.slice(0, 1), guideSeen: false });
    openLink();
    render(<App />);
    await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(screen.queryByRole("link", { name: "Guide" })).not.toBeInTheDocument();
  });

  it("opens from the Guide link in the console header at any time", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink();
    render(<App />);
    await repoCard("acme/gears");
    const link = within(screen.getByRole("banner")).getByRole("link", { name: "Guide" });
    expect(link).not.toHaveAttribute("aria-current");
    fireEvent.click(link);
    await guide();
    expect(link).toHaveAttribute("aria-current", "page");
    expect(screen.queryByRole("complementary", { name: "Side panel" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Go to the console" }));
    expect(await repoCard("acme/gears")).toBeInTheDocument();
    expect(link).not.toHaveAttribute("aria-current");
  });

  it("ticks what is done and shows how to do the rest", async () => {
    const api = installFakeApi({ repos: [gears, widgets], accounts, guideSeen: true });
    api.guide = { installed: { "": true }, setUp: { "acme/gears": true } };
    openLink("/guide");
    render(<App />);
    const g = await guide();

    const def = await within(g).findByRole("listitem", { name: "mattpocock-skills in the default account" });
    expect(def).toHaveAttribute("data-done", "true");
    expect(def).not.toHaveTextContent("/plugin install");
    const work = item(g, "mattpocock-skills in the work account");
    expect(work).toHaveAttribute("data-done", "false");
    expect(work).toHaveTextContent("CLAUDE_CONFIG_DIR=/Users/me/.claude-work claude");
    expect(work).toHaveTextContent("/plugin marketplace add mattpocock/skills");
    expect(work).toHaveTextContent("/plugin install mattpocock-skills@mattpocock");

    expect(item(g, "acme/gears set up for the skills")).toHaveAttribute("data-done", "true");
    const notSetUp = item(g, "acme/widgets set up for the skills");
    expect(notSetUp).toHaveAttribute("data-done", "false");
    expect(notSetUp).toHaveTextContent("/setup-matt-pocock-skills");
    expect(notSetUp).toHaveTextContent("/code/widgets");

    expect(item(g, "acme/gears labels on GitHub")).toHaveAttribute("data-done", "true");
    const noLabel = item(g, "acme/widgets labels on GitHub");
    expect(noLabel).toHaveAttribute("data-done", "false");
    fireEvent.click(within(noLabel).getByRole("button", { name: "Create in-progress" }));
    await waitFor(() => expect(item(g, "acme/widgets labels on GitHub")).toHaveAttribute("data-done", "true"));
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/labels",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", name: "in-progress" },
    });
  });

  it("sends a repo with its own clone to a Claude terminal in the console, not to a folder", async () => {
    const sprockets = repo("acme/sprockets", { folder: "", labels, queue: [], missingLabels: [] });
    installFakeApi({ repos: [gears, sprockets], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const own = await within(await guide()).findByRole("listitem", { name: "acme/sprockets set up for the skills" });
    expect(own).toHaveAttribute("data-done", "false");
    expect(own).toHaveTextContent("Open a Claude terminal in acme/sprockets from the console");
    expect(own).toHaveTextContent("/setup-matt-pocock-skills");
    expect(own).not.toHaveTextContent("code-factory/acme/sprockets");
    expect(item(await guide(), "acme/gears set up for the skills")).toHaveTextContent("/code/gears");
  });

  it("shows the default account's install commands without CLAUDE_CONFIG_DIR", async () => {
    installFakeApi({ repos: [gears], accounts: accounts.slice(0, 1), guideSeen: true });
    openLink("/guide");
    render(<App />);
    const def = await within(await guide()).findByRole("listitem", { name: "mattpocock-skills in the default account" });
    expect(def).toHaveAttribute("data-done", "false");
    expect(def).not.toHaveTextContent("CLAUDE_CONFIG_DIR");
    expect(def).toHaveTextContent("/plugin install mattpocock-skills@mattpocock");
  });

  it("says a spec is an issue with sub-issues, and names no spec label", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const steps = within(await guide()).getByRole("list", { name: "The workflow" });
    expect(steps).toHaveTextContent("Having sub-issues is what makes the spec a spec to Code Factory: no label says so.");
    expect(steps.textContent).not.toMatch(/spec label|labelled spec/);
    expect(steps).toHaveTextContent(
      "queues a spec once one of its sub-issues is labelled ready and not blocked, whether or not the spec itself is labelled, unless the spec still has the triage label.",
    );
  });

  it("walks through the workflow: the skills in order, then Code Factory", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const steps = within(await guide()).getByRole("list", { name: "The workflow" });
    const text = steps.textContent ?? "";
    const at = (s: string) => {
      expect(text).toContain(s);
      return text.indexOf(s);
    };
    expect(at("/grill-with-docs")).toBeLessThan(at("/to-spec"));
    expect(at("/to-spec")).toBeLessThan(at("/to-tickets"));
    expect(at("/to-tickets")).toBeLessThan(at("/triage"));
    expect(at("/triage")).toBeLessThan(at("Auto"));
  });

  it("links the docs home above the checklist, while it loads and once it has", async () => {
    const api = installFakeApi({ repos: [gears], accounts, guideSeen: true });
    let answer = () => {};
    api.holdGuide = new Promise((resolve) => (answer = resolve));
    openLink("/guide");
    render(<App />);
    const g = await guide();
    expect(g).toHaveTextContent("Checking…");
    expectDocsLink(g, "Code Factory docs", "https://codefactory.cloud/docs/");

    answer();
    const checklist = await within(g).findByRole("list", { name: "Checklist" });
    const link = expectDocsLink(g, "Code Factory docs", "https://codefactory.cloud/docs/");
    expect(link.compareDocumentPosition(checklist) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("links the docs page that goes through the same steps, even when the checklist fails to load", async () => {
    const api = installFakeApi({ repos: [gears], accounts, guideSeen: true });
    api.guideRefusal = { status: 500, error: "couldn't read the plugins" };
    openLink("/guide");
    render(<App />);
    const g = await guide();
    await within(g).findByRole("alert");
    expectDocsLink(g, "Prepare your work", "https://codefactory.cloud/docs/prepare-your-work/");
  });

  it("links the docs home when the checklist fails to load", async () => {
    const api = installFakeApi({ repos: [gears], accounts, guideSeen: true });
    api.guideRefusal = { status: 500, error: "couldn't read the plugins" };
    openLink("/guide");
    render(<App />);
    const g = await guide();
    expect(await within(g).findByRole("alert")).toHaveTextContent("couldn't read the plugins");
    expectDocsLink(g, "Code Factory docs", "https://codefactory.cloud/docs/");
  });

  it("links each topic of the workflow to its docs page, once each", async () => {
    installFakeApi({ repos: [gears], accounts, guideSeen: true });
    openLink("/guide");
    render(<App />);
    const steps = within(await guide()).getByRole("list", { name: "The workflow" });
    const concepts = "https://codefactory.cloud/docs/concepts/";
    expectDocsLink(steps, "one job", `${concepts}jobs/`);
    expectDocsLink(steps, "queue", `${concepts}queue/`);
    expectDocsLink(steps, "Merge", `${concepts}merging/`);
    expectDocsLink(steps, "account's usage", `${concepts}accounts-and-usage/`);
    expect(within(steps).getAllByRole("link")).toHaveLength(4);
    expect(steps).toHaveTextContent("Auto pauses while the account's usage is at its usage cap.");
  });
});
