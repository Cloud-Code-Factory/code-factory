// The latest-version label on the Install page: it reads the tap's latest release from GitHub when someone visits, and shows
// its tag. Any failure shows no label and throws nothing.
import { afterEach, describe, expect, it, vi } from "vitest";
import { showLatestVersion } from "../src/latest-version";

function label(): HTMLElement {
  document.body.innerHTML = `<span data-latest-version hidden></span>`;
  return document.querySelector<HTMLElement>("[data-latest-version]")!;
}

function respond(status: number, body: string): typeof fetch {
  return vi.fn(async () => new Response(body, { status, headers: { "content-type": "application/json" } }));
}

afterEach(() => vi.restoreAllMocks());

describe("the latest-version label", () => {
  it("shows the tap's latest release tag", async () => {
    const el = label();
    const fetch = respond(200, JSON.stringify({ tag_name: "v1.4.0", name: "v1.4.0" }));
    await showLatestVersion(el, fetch);
    expect(fetch).toHaveBeenCalledWith(
      "https://api.github.com/repos/Cloud-Code-Factory/homebrew-tap/releases/latest",
      expect.anything(),
    );
    expect(el.textContent).toBe("v1.4.0");
    expect(el.hidden).toBe(false);
  });

  const failures: [string, () => typeof fetch][] = [
    ["a network error", () => vi.fn(async () => Promise.reject(new TypeError("Failed to fetch")))],
    ["a 403 rate limit", () => respond(403, JSON.stringify({ message: "API rate limit exceeded" }))],
    ["a 404 (no release)", () => respond(404, JSON.stringify({ message: "Not Found" }))],
    ["bad JSON", () => respond(200, "<html>not json")],
    ["a release with no tag", () => respond(200, JSON.stringify({ name: "x" }))],
  ];

  for (const [what, make] of failures) {
    it(`shows no label and raises nothing on ${what}`, async () => {
      const el = label();
      const errors = vi.spyOn(console, "error");
      await expect(showLatestVersion(el, make())).resolves.toBeUndefined();
      expect(el.hidden).toBe(true);
      expect(el.textContent).toBe("");
      expect(errors).not.toHaveBeenCalled();
    });
  }
});
