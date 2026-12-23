import { act, createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { JobTerminal } from "./Terminal";
import { resetTerminals, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// Images pasted, dropped or picked in a Claude window go to its machine, and each one's path there into the prompt as
// a paste of its own, which Claude Code makes an attached image.

vi.mock("./api", async (real) => ({ ...(await real<typeof import("./api")>()), addImage: vi.fn() }));
const { addImage } = await import("./api");
const added = vi.mocked(addImage);

const image = (name = "image.png", type = "image/png") => new File(["x"], name, { type });
const data = (files: File[], text = "") => ({ files, types: files.length ? ["Files"] : ["text/plain"], getData: (t: string) => (t === "text/plain" ? text : "") });
const typed = () => sockets[0]!.socket.sent.filter((d) => typeof d !== "string").map((d) => new TextDecoder().decode(d as Uint8Array));
const settle = () => act(async () => void (await new Promise((r) => setTimeout(r, 0))));

// paste pastes into xterm's own input, and says whether the page took it from xterm.
async function paste(files: File[], text = ""): Promise<boolean> {
  const el = terms[0]!.textarea!;
  const e = createEvent.paste(el, { clipboardData: data(files, text) });
  fireEvent(el, e);
  await settle();
  return e.defaultPrevented;
}

const claude = <JobTerminal jobId="j1" name="widgets-spec-1" claude />;

beforeEach(() => {
  resetTerminals();
  let n = 0;
  added.mockReset().mockImplementation(async () => `/home/me/.code-factory/images/j1/${++n}.png`);
});
afterEach(() => screenWidth(1200, "fine"));

describe("images in a Claude window", () => {
  it("adds a pasted image to a job's prompt", async () => {
    render(claude);
    const f = image();
    expect(await paste([f])).toBe(true);
    expect(added).toHaveBeenCalledWith({ job: "j1" }, f);
    expect(typed()).toEqual(["\x1b[200~/home/me/.code-factory/images/j1/1.png\x1b[201~"]);
    expect(screen.queryByText(/image/)).not.toBeInTheDocument();
  });

  it("names a blank terminal by its id, and pastes several images one by one, in order", async () => {
    render(<JobTerminal jobId="blank:t1" blankTerminal="t1" name="c" claude />);
    await paste([image("a.png"), image("b.jpg", "image/jpeg")]);
    expect(added.mock.calls.map(([to, f]) => [to, (f as File).name])).toEqual([
      [{ terminal: "t1" }, "a.png"],
      [{ terminal: "t1" }, "b.jpg"],
    ]);
    expect(typed().map((d) => d.match(/\d\.png/)?.[0])).toEqual(["1.png", "2.png"]);
  });

  it("leaves text to xterm, with or without a picture of it, but takes a copied file with its name", async () => {
    render(claude);
    expect(await paste([], "hello")).toBe(false);
    expect(await paste([image()], "A1\tB1")).toBe(false);
    expect(await paste([image("notes.pdf", "application/pdf")])).toBe(false);
    expect(added).not.toHaveBeenCalled();
    expect(await paste([image("cat.png")], "cat.png")).toBe(true);
    expect(added).toHaveBeenCalledTimes(1);
  });

  it("takes a dropped image", async () => {
    render(claude);
    fireEvent.drop(terms[0]!.textarea!, { dataTransfer: data([image()]) });
    await settle();
    expect(typed()).toHaveLength(1);
    expect(terms[0]!.focused).toBe(1);
  });

  it("says why an image couldn't be added, and pastes nothing", async () => {
    added.mockRejectedValueOnce(new Error("it's larger than 10 MB"));
    render(claude);
    await paste([image()]);
    expect(screen.getByText("Couldn't add the image: it's larger than 10 MB")).toBeInTheDocument();
    expect(typed()).toEqual([]);
    await paste([image()]); // the next one still goes
    expect(typed()).toHaveLength(1);
  });

  it("still says one of several couldn't be added once the others have been", async () => {
    added.mockRejectedValueOnce(new Error("it's larger than 10 MB"));
    render(claude);
    await paste([image("a.png"), image("b.png")]);
    expect(typed()).toHaveLength(1);
    expect(screen.getByText("Couldn't add every image: it's larger than 10 MB")).toBeInTheDocument();
  });

  it("says so when the connection is lost while the image is on its way, and adds the next once it is back", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    render(claude);
    await paste([image()]);
    const { socket } = sockets[0]!;
    act(() => socket.onclose?.({ code: 1006 }));
    arrive("/p.png");
    await settle();
    expect(typed()).toEqual([]);
    expect(screen.getByText("Couldn't add the image: the terminal isn't connected")).toBeInTheDocument();
    fireEvent(window, new Event("online"));
    await settle();
    const back = sockets[1]!.socket;
    act(() => back.onmessage?.({ data: new ArrayBuffer(1) }));
    await paste([image()]);
    expect(back.sent.filter((d) => typeof d !== "string")).toHaveLength(1);
  });

  it("pastes nothing into a terminal closed while the image was on its way", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    const page = render(claude);
    await paste([image()]);
    expect(screen.getByText("Adding the image…")).toBeInTheDocument();
    page.unmount();
    arrive("/p.png");
    await settle();
    expect(typed()).toEqual([]);
  });

  it.each([
    ["a shell", <JobTerminal key="s" jobId="blank:t1" blankTerminal="t1" name="shell" copyNotice />],
    ["a tmux window code-factory doesn't own", <JobTerminal key="w" jobId="tmux:@3" tmuxWindow="@3" name="w" copyNotice />],
  ])("takes none in %s", async (_, page) => {
    screenWidth(390, "coarse");
    render(page);
    expect(await paste([image()])).toBe(false);
    expect(added).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Add image" })).not.toBeInTheDocument();
  });
});

describe("on a touch screen", () => {
  beforeEach(() => screenWidth(390, "coarse"));

  it("adds the images picked with Add image", async () => {
    render(claude);
    expect(screen.getByRole("button", { name: "Add image" })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Images to add"), { target: { files: [image()] } });
    await settle();
    expect(typed()).toHaveLength(1);
  });

  it("adds one pasted into the compose box, keeping what is typed there", async () => {
    render(claude);
    const box = screen.getByRole("textbox", { name: "Type to the terminal" });
    fireEvent.change(box, { target: { value: "look at" } });
    fireEvent.paste(box, { clipboardData: data([image()]) });
    await settle();
    expect(typed()).toHaveLength(1);
    expect(box).toHaveValue("look at");
  });
});
