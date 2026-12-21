import { afterEach, describe, expect, it, vi } from "vitest";
import { numbers, skipItem, startJob } from "./api";
import { itemMatches, matcher } from "./QueueSections";

// A queue item's fields depend on its kind (internal/tracker Item, omitempty): the console never makes up a number for
// a spec sent without one, so it neither shows nor posts #0.
describe("an item's numbers", () => {
  afterEach(() => vi.restoreAllMocks());

  it("are a spec's number, or a group's issue numbers", () => {
    expect(numbers({ kind: "spec", number: 7, title: "Seven" })).toEqual([7]);
    expect(numbers({ kind: "issues", issues: [{ number: 1, title: "a" }, { number: 2, title: "b" }] })).toEqual([1, 2]);
  });

  it("are none for a spec sent without its number, and nothing is posted for it", async () => {
    const it0 = { kind: "spec" as const, title: "No number" };
    expect(numbers(it0)).toEqual([]);
    expect(itemMatches(it0, matcher("0")!)).toBe(false);
    const fetch = vi.spyOn(globalThis, "fetch");
    await expect(startJob("acme/widgets", it0)).rejects.toThrow("without its issue numbers");
    await expect(skipItem("acme/widgets", it0)).rejects.toThrow("without its issue numbers");
    expect(fetch).not.toHaveBeenCalled();
  });
});
