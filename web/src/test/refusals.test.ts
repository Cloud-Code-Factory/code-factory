import { describe, expect, it } from "vitest";
import { refusals } from "./refusals";

describe("the refusal recordings", () => {
  it("lists every recording the Go tests write, by its file's name", () => {
    const files = Object.keys(import.meta.glob("./refusals/*.json")).map((f) => f.replace(/^\.\/refusals\/(.*)\.json$/, "$1"));
    expect(Object.keys(refusals).sort()).toEqual(files.sort());
  });

  it("holds a refusal's status and sentence", () => {
    for (const [name, r] of Object.entries(refusals)) {
      expect(r.status, name).toBeGreaterThanOrEqual(400);
      expect(r.error, name).not.toBe("");
    }
  });
});
