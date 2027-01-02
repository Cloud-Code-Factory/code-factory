import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo as repoOf } from "./test/builders";
import { repoCard } from "./test/views";

const repo: RepoState = repoOf("acme/widgets", {
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" },
  missingLabels: [{ role: "inProgress", name: "in-progress" }],
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function panel() {
  return repoCard("acme/widgets");
}

describe("missing labels", () => {
  it("warns about a label the repo hasn't got on GitHub, with a Create button", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const missing = within(await panel()).getByRole("list", { name: "Missing labels" });
    expect(missing).toHaveTextContent("in-progress");
    expect(missing).toHaveTextContent("Start is refused until it exists");
    expect(within(missing).getByRole("button", { name: "Create in-progress" })).toBeInTheDocument();
  });

  it("creates the label with a click, and the warning clears", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Create in-progress" }));
    await waitFor(() => expect(within(screen.getByRole("region", { name: "acme/widgets" })).queryByRole("list", { name: "Missing labels" })).toBeNull());
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/labels",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", name: "in-progress" },
    });
  });

  it("shows no warning when every label is there", async () => {
    installFakeApi({ repos: [{ ...repo, missingLabels: [] }] });
    openLink();
    render(<App />);
    expect(within(await panel()).queryByRole("list", { name: "Missing labels" })).toBeNull();
  });
});
