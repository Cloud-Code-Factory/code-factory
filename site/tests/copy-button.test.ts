// The home page's Copy button (src/copy-button.ts).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { COPIED_MS, copyButton } from "../src/copy-button";

const COMMAND = "brew install --cask cloud-code-factory/tap/code-factory";

function install() {
  document.body.innerHTML = `
    <div><code>${COMMAND}</code><button data-copy="${COMMAND}"><span data-copy-label>Copy</span></button><span role="status"></span></div>`;
  copyButton(document.querySelector("div")!);
  return {
    click: async () => {
      document.querySelector("button")!.click();
      await vi.advanceTimersByTimeAsync(0);
    },
    label: () => document.querySelector("[data-copy-label]")!.textContent,
    status: () => document.querySelector("[role=status]")!.textContent,
  };
}

const writeText = vi.fn<(text: string) => Promise<void>>();

beforeEach(() => {
  vi.useFakeTimers();
  writeText.mockReset().mockResolvedValue();
  vi.stubGlobal("navigator", { clipboard: { writeText } });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("the Copy button", () => {
  it("copies the exact command, says so on the button and to a screen reader, then goes back", async () => {
    const b = install();
    await b.click();
    expect(writeText).toHaveBeenCalledExactlyOnceWith(COMMAND);
    expect(b.label()).toBe("Copied");
    expect(b.status()).toBe("Install command copied");
    await vi.advanceTimersByTimeAsync(COPIED_MS);
    expect(b.label()).toBe("Copy");
    expect(b.status()).toBe("");
  });

  it("selects the command, and never says it was copied, when the browser refuses", async () => {
    writeText.mockRejectedValue(new Error("denied"));
    const b = install();
    await b.click();
    expect(b.label()).toBe("Selected");
    expect(b.status()).toContain("selected");
    expect(document.getSelection()!.toString()).toBe(COMMAND);
  });
});
