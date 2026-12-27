import { act, createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { JobTerminal } from "./Terminal";
import { resetTerminals, sockets, terms } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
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

const ADDING = "Adding the image… You can send once it's in.";
const NOT_IMAGES = "only PNG, JPEG, GIF and WebP work";
const claude = <JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-1" claude />;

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
    render(<JobTerminal target={{ kind: "blank", id: "t1" }} name="c" claude />);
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
    expect(await paste([image("notes.pdf", "application/pdf")], "notes.pdf")).toBe(false);
    expect(added).not.toHaveBeenCalled();
    expect(await paste([image("cat.png")], "cat.png")).toBe(true);
    expect(added).toHaveBeenCalledTimes(1);
    expect(await paste([image("a.png"), image("b.png")], "a.png\nb.png")).toBe(true);
    expect(added).toHaveBeenCalledTimes(3);
  });

  it("takes a dropped image", async () => {
    render(claude);
    fireEvent.drop(terms[0]!.textarea!, { dataTransfer: data([image()], "https://example.com/cat") }); // as from a web page
    await settle();
    expect(typed()).toHaveLength(1);
    expect(terms[0]!.focused).toBe(1);
  });

  it("says a dropped file of another kind isn't added, and adds the images with it", async () => {
    render(claude);
    fireEvent.drop(terms[0]!.textarea!, { dataTransfer: data([image("a.heic", "image/heic")]) });
    await settle();
    expect(screen.getByText(`Couldn't add the image: ${NOT_IMAGES}`)).toBeInTheDocument();
    fireEvent.drop(terms[0]!.textarea!, { dataTransfer: data([image("a.pdf", "application/pdf"), image()]) });
    await settle();
    expect(typed()).toHaveLength(1);
    expect(screen.getByText(`Couldn't add every file: ${NOT_IMAGES}`)).toBeInTheDocument();
  });

  it("holds Enter while an image is on its way, and nothing else typed", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    render(claude);
    await paste([image()]);
    terms[0]!.input("a");
    terms[0]!.input("\r");
    expect(typed()).toEqual(["a"]);
    arrive("/p.png");
    await settle();
    terms[0]!.input("\r");
    expect(typed()).toEqual(["a", "\x1b[200~/p.png\x1b[201~", "\r"]);
  });

  it("says why an image couldn't be added, and pastes nothing", async () => {
    added.mockRejectedValueOnce(new Error(refusals.imageTooLarge.error));
    render(claude);
    await paste([image()]);
    expect(screen.getByText(`Couldn't add the image: ${refusals.imageTooLarge.error}`)).toBeInTheDocument();
    expect(typed()).toEqual([]);
    await paste([image()]); // the next one still goes
    expect(typed()).toHaveLength(1);
  });

  it("still says one of several couldn't be added once the others have been", async () => {
    added.mockRejectedValueOnce(new Error(refusals.imageTooLarge.error));
    render(claude);
    await paste([image("a.png"), image("b.png")]);
    expect(typed()).toHaveLength(1);
    expect(screen.getByText(`Couldn't add every file: ${refusals.imageTooLarge.error}`)).toBeInTheDocument();
  });

  const sent = (n: number) => sockets[n]!.socket.sent.filter((d) => typeof d !== "string").map((d) => new TextDecoder().decode(d as Uint8Array));

  it("waits for a connection lost while the image is on its way, then pastes it", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    render(claude);
    await paste([image()]);
    act(() => sockets[0]!.socket.onclose?.({ code: 1006 }));
    arrive("/p.png");
    await settle();
    expect(screen.getByText(ADDING)).toBeInTheDocument();
    fireEvent(window, new Event("online"));
    await settle();
    expect(sent(1)).toEqual([]);
    act(() => sockets[1]!.socket.onmessage?.({ data: new ArrayBuffer(1) }));
    await settle();
    expect(sent(0)).toEqual([]);
    expect(sent(1)).toEqual(["\x1b[200~/p.png\x1b[201~"]);
    expect(screen.queryByText(ADDING)).not.toBeInTheDocument();
  });

  it("pastes nothing into a socket that hasn't shown it is alive since the page came back", async () => {
    render(claude);
    act(() => sockets[0]!.socket.onmessage?.({ data: new ArrayBuffer(1) }));
    fireEvent(document, new Event("visibilitychange")); // back from the phone's camera
    await paste([image()]);
    expect(sent(0)).toEqual([]);
    act(() => sockets[0]!.socket.onmessage?.({ data: '{"type":"pong"}' }));
    await settle();
    expect(sent(0)).toHaveLength(1);
  });

  it("says so when the session ends before the image can be pasted", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    render(claude);
    await paste([image()]);
    act(() => sockets[0]!.socket.onclose?.({ code: 1006 }));
    arrive("/p.png");
    await settle();
    fireEvent(window, new Event("online"));
    await settle();
    act(() => sockets[1]!.socket.onclose?.({ code: 4000 }));
    await settle();
    expect(screen.getByText("Couldn't add the image: the terminal isn't connected")).toBeInTheDocument();
  });

  it("pastes nothing into a terminal closed while the image was on its way", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    const page = render(claude);
    await paste([image()]);
    expect(screen.getByText(ADDING)).toBeInTheDocument();
    page.unmount();
    arrive("/p.png");
    await settle();
    expect(typed()).toEqual([]);
  });

  it.each([
    ["a shell", <JobTerminal key="s" target={{ kind: "blank", id: "t1" }} name="shell" copyNotice />],
    ["a tmux window code-factory doesn't own", <JobTerminal key="w" target={{ kind: "window", id: "@3" }} name="w" copyNotice />],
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

  it("keeps what is typed when Send is tapped while an image is on its way", async () => {
    let arrive = (_: string) => {};
    added.mockImplementationOnce(() => new Promise((r) => (arrive = r)));
    render(claude);
    const box = screen.getByRole("textbox", { name: "Type to the terminal" });
    fireEvent.paste(box, { clipboardData: data([image()]) });
    await settle();
    fireEvent.change(box, { target: { value: "look at" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(box).toHaveValue("look at");
    arrive("/p.png");
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(typed()).toEqual(["\x1b[200~/p.png\x1b[201~", "look at\r"]);
    expect(box).toHaveValue("");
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
