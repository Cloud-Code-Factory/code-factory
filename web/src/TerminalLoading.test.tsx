import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { sockets, terms } from "./test/fakeTerminal";

// The live terminal's code (LiveTerminal.tsx, which brings in xterm) downloads when a terminal first opens. The
// other tests start with it loaded (test/setup.ts); each of these starts as a fresh page does, with its download
// stood in for by download, which the test settles.
let download: { asked: number; finish: () => void; fail: () => void };
const reloadPage = vi.fn();
let page: typeof import("./Terminal");

beforeEach(async () => {
  vi.resetModules();
  reloadPage.mockClear();
  vi.doMock("./reload", () => ({ reloadPage }));
  const real = await vi.importActual<typeof import("./LiveTerminal")>("./LiveTerminal");
  let finish = () => {};
  let fail = () => {};
  const downloaded = new Promise<void>((resolve, reject) => {
    finish = resolve;
    fail = () => reject(new TypeError("Failed to fetch dynamically imported module"));
  });
  download = { asked: 0, finish, fail };
  vi.doMock("./LiveTerminal", async () => {
    download.asked++;
    await downloaded;
    return { LiveTerminal: real.LiveTerminal };
  });
  page = await import("./Terminal");
});

// The next test's setup loads the real one.
afterEach(() => {
  vi.doUnmock("./LiveTerminal");
  vi.doUnmock("./reload");
  vi.resetModules();
});

const settle = (how: () => void) =>
  act(async () => {
    how();
    await vi.dynamicImportSettled();
  });
const asked = () => vi.waitFor(() => expect(download.asked).toBe(1));

describe("loading the live terminal", () => {
  it("says it is loading, then shows the terminal, downloading once for every terminal", async () => {
    const { JobTerminal } = page;
    render(
      <>
        <JobTerminal target={{ kind: "job", id: "j1" }} name="one" />
        <JobTerminal target={{ kind: "job", id: "j2" }} name="two" />
      </>,
    );
    await asked();
    expect(screen.getByRole("region", { name: "Terminal: one" })).toHaveTextContent("Loading the terminal…");
    expect(sockets).toHaveLength(0);

    await settle(download.finish);
    await vi.waitFor(() => expect(sockets.map((s) => s.job)).toEqual(["j1", "j2"]));
    expect(screen.queryByText("Loading the terminal…")).not.toBeInTheDocument();

    // One opened later is there at once.
    render(<JobTerminal target={{ kind: "job", id: "j3" }} name="three" />);
    expect(sockets.map((s) => s.job)).toEqual(["j1", "j2", "j3"]);
    expect(download.asked).toBe(1);
  });

  it("never downloads it where the terminal isn't allowed", async () => {
    const { JobTerminal, TerminalAllowed } = page;
    render(
      <TerminalAllowed.Provider value={false}>
        <JobTerminal target={{ kind: "job", id: "j1" }} name="one" />
      </TerminalAllowed.Provider>,
    );
    await act(() => vi.dynamicImportSettled());
    expect(screen.getByRole("status")).toHaveTextContent("The live terminal isn't available from another device.");
    expect(download.asked).toBe(0);
  });

  it("gives the terminal the keyboard once it is ready, when asked to while it loaded", async () => {
    const { JobTerminal } = page;
    const onFocused = vi.fn();
    const { rerender } = render(<JobTerminal target={{ kind: "job", id: "j1" }} name="one" focusTick={0} onFocused={onFocused} />);
    await asked();
    rerender(<JobTerminal target={{ kind: "job", id: "j1" }} name="one" focusTick={1} onFocused={onFocused} />);
    expect(onFocused).not.toHaveBeenCalled();

    await settle(download.finish);
    await vi.waitFor(() => expect(terms).toHaveLength(1));
    expect(terms[0]!.focused).toBe(1);
    expect(onFocused).toHaveBeenCalledTimes(1);
  });

  it("drops the request for the keyboard when you go to a field while it loads", async () => {
    const { JobTerminal } = page;
    const { useState } = await import("react");
    // Drops the request once it is reported, as App does.
    function Page() {
      const [tick, setTick] = useState(1);
      return (
        <>
          <button type="button">Elsewhere</button>
          <input aria-label="Name" />
          <output>{tick}</output>
          <JobTerminal target={{ kind: "job", id: "j1" }} name="one" focusTick={tick} onFocused={() => setTick(0)} />
        </>
      );
    }
    render(<Page />);
    await asked();
    act(() => screen.getByRole("button", { name: "Elsewhere" }).focus());
    expect(screen.getByText("1")).toBeInTheDocument();
    act(() => screen.getByLabelText("Name").focus());
    expect(screen.getByText("0")).toBeInTheDocument();

    await settle(download.finish);
    await vi.waitFor(() => expect(terms).toHaveLength(1));
    expect(terms[0]!.focused).toBe(0);
    expect(screen.getByLabelText("Name")).toHaveFocus();
  });

  it("leaves the keyboard alone when nothing asked for it", async () => {
    const { JobTerminal } = page;
    render(<JobTerminal target={{ kind: "job", id: "j1" }} name="one" />);
    await settle(download.finish);
    await vi.waitFor(() => expect(terms).toHaveLength(1));
    expect(terms[0]!.focused).toBe(0);
  });

  it("says when the download failed, offers to reload the page, and leaves the rest of the page working", async () => {
    const { JobTerminal } = page;
    render(
      <>
        <button type="button">Elsewhere</button>
        <JobTerminal target={{ kind: "job", id: "j1" }} name="one" />
      </>,
    );
    await asked();
    await settle(download.fail);
    expect(await screen.findByText(/the terminal couldn't load/i)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Elsewhere" })).toBeInTheDocument();
    expect(reloadPage).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Reload the page" }));
    expect(reloadPage).toHaveBeenCalledTimes(1);

    // Another terminal opened on this page says so too: only a new page can load it.
    render(<JobTerminal target={{ kind: "job", id: "j2" }} name="two" />);
    await vi.waitFor(() => expect(screen.getByRole("region", { name: "Terminal: two" })).toHaveTextContent(/couldn't load/i));
    expect(download.asked).toBe(1);
  });
});
