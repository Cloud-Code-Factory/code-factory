import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { page } from "./token";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { job, passkey, remote as remoteOf, repo } from "./test/builders";
import { screenWidth } from "./test/screen";
import { repoCard } from "./test/views";

const widgets = repo("acme/widgets", { folder: "/repos/widgets" });

const working = job({ id: "j1", numbers: [3] });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("remote access", () => {
  it("shows no remote access chip while remote access is off", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf() });
    openLink();
    render(<App />);
    await repoCard("acme/widgets");
    expect(screen.queryByText(/Remote access is on/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Remote access/ })).not.toBeInTheDocument();
  });

  it("shows a chip in the header, not a row above the console, with the remote link on the Mac's console", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN" }) });
    openLink();
    render(<App />);
    const header = await screen.findByRole("banner");
    const chip = await within(header).findByRole("button", { name: /Remote access/ });
    expect(chip).toHaveTextContent("Remote: LAN");
    expect(chip).toHaveAccessibleName(/LAN/);
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(within(screen.getByRole("main")).queryByRole("note", { name: "Remote access" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /remote link/i })).not.toBeInTheDocument();
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    const popover = document.getElementById(chip.getAttribute("aria-controls")!)!;
    expect(popover).toHaveTextContent("Remote access is on: LAN");
    const link = within(popover).getByRole("link", { name: /remote link/i });
    expect(link).toHaveAttribute("href", `/remote-link?token=${FAKE_TOKEN}`);
    expect(link).toHaveAttribute("target", "_blank");
  });

  it("closes the chip's popover on Escape and on a click outside it", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN" }) });
    openLink();
    render(<App />);
    const chip = await screen.findByRole("button", { name: /Remote access/ });
    fireEvent.click(chip);
    expect(screen.getByRole("link", { name: /remote link/i })).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("link", { name: /remote link/i })).not.toBeInTheDocument();
    fireEvent.click(chip);
    expect(screen.getByRole("link", { name: /remote link/i })).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole("main"));
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("link", { name: /remote link/i })).not.toBeInTheDocument();
    fireEvent.click(chip);
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "false");
  });

  it("shows the chip on a remote device, without the remote link or a popover", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    openLink();
    render(<App />);
    const header = await screen.findByRole("banner");
    const chip = await within(header).findByRole("note", { name: /Remote access/ });
    expect(chip).toHaveTextContent("Remote: LAN");
    expect(chip).toHaveAttribute("title", expect.stringContaining("Remote access is on: LAN"));
    expect(within(header).queryByRole("button", { name: /Remote access/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /remote link/i })).not.toBeInTheDocument();
  });

  it("hides the live terminal on a remote device that may not open it", async () => {
    installFakeApi({ repos: [widgets], jobs: [working], remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    openLink();
    render(<App />);
    const term = await screen.findByRole("region", { name: "Terminal: widgets-spec-3" });
    expect(term).toHaveTextContent(/live terminal isn't available from another device/);
    expect(sockets).toHaveLength(0);
    const panel = await repoCard("acme/widgets");
    expect(within(panel).queryByRole("button", { name: "Open a shell in acme/widgets" })).not.toBeInTheDocument();
  });

  it("opens the live terminal on a remote device allowed to", async () => {
    installFakeApi({ repos: [widgets], jobs: [working], remote: remoteOf({ level: "LAN", remote: true }) });
    openLink();
    render(<App />);
    await screen.findByRole("region", { name: "Terminal: widgets-spec-3" });
    expect(sockets.length).toBeGreaterThan(0);
  });

  it("offers the passkeys only on the Mac's console, while the Internet level is on", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN" }) });
    openLink();
    const { unmount } = render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    expect(screen.getByRole("link", { name: /remote link/i })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Passkeys" })).not.toBeInTheDocument();
    unmount();
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", remote: true, internet: true }) });
    render(<App />);
    await screen.findByRole("note", { name: /Remote access/ });
    expect(screen.queryByRole("button", { name: "Passkeys" })).not.toBeInTheDocument();
  });

  it("opens the Passkeys dialog from the chip's popover at the Internet level", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN and Internet", internet: true }) });
    openLink();
    render(<App />);
    const chip = await screen.findByRole("button", { name: /Remote access/ });
    expect(chip).toHaveTextContent("Remote: LAN and Internet");
    expect(screen.queryByRole("button", { name: "Passkeys" })).not.toBeInTheDocument();
    fireEvent.click(chip);
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    expect(await screen.findByRole("dialog", { name: "Passkeys" })).toBeInTheDocument();
  });

  it("leaves a clear gap above the popover's Passkeys button, not the popover's tight line spacing", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "LAN and Internet", internet: true }) });
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    const row = screen.getByRole("button", { name: "Passkeys" }).parentElement;
    expect(row).toHaveClass("remote-popover-actions");
    expect(screen.getByRole("link", { name: /remote link/ }).parentElement).not.toHaveClass("remote-popover-actions");

    const css = readFileSync(join(import.meta.dirname, "console.css"), "utf8");
    const rule = (selector: string) => css.match(new RegExp(`\\n${selector}\\s*\\{([^}]*)\\}`))?.[1];
    expect(rule("\\.remote-popover p")).toMatch(/margin:\s*var\(--s1\) 0/);
    expect(rule("\\.remote-popover \\.remote-popover-actions")).toMatch(/margin-top:\s*var\(--s3\)/);
  });

  it("lists the passkeys, waiting ones with where to approve them, and never approves", async () => {
    const api = installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    api.passkeys = [
      passkey({ id: "b2", name: "Safari on iPhone", address: "203.0.113.9", hostname: "cf.example.net", added: "2026-12-18T12:00:00Z", approved: false, current: true }),
      passkey({ id: "a1", name: "Firefox on Mac", address: "198.51.100.4", hostname: "cf.example.net", added: "2026-12-17T12:00:00Z", lastUsed: "2026-12-18T09:00:00Z", approved: true, current: true }),
      passkey({ id: "c3", name: "Chrome on Pixel", address: "198.51.100.5", hostname: "old.example.net", added: "2026-12-01T12:00:00Z", approved: true, current: false }),
    ];
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    const waiting = await within(dialog).findByRole("listitem", { name: /Safari on iPhone/ });
    expect(waiting).toHaveTextContent("Waiting for approval");
    expect(waiting).toHaveTextContent("code-factory remote approve b2");
    expect(waiting).toHaveTextContent("203.0.113.9");
    expect(within(dialog).getByRole("listitem", { name: /Chrome on Pixel/ })).toHaveTextContent(/old\.example\.net.*no longer signs in/);
    expect(within(dialog).queryByRole("button", { name: /approve/i })).not.toBeInTheDocument();
    expect(dialog).toHaveTextContent(/hostname changes/i);
  });

  it("revokes a passkey", async () => {
    const api = installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    api.passkeys = [passkey({ id: "a1", name: "Firefox on Mac", address: "198.51.100.4", hostname: "cf.example.net", added: "2026-12-17T12:00:00Z", approved: true, current: true })];
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    const row = await within(dialog).findByRole("listitem", { name: /Firefox on Mac/ });
    fireEvent.click(within(row).getByRole("button", { name: "Revoke" }));
    await waitFor(() => expect(within(dialog).queryByRole("listitem", { name: /Firefox on Mac/ })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/passkeys/revoke", token: FAKE_TOKEN, body: { id: "a1" } });
  });

  it("adds a passkey: the enrollment link and its QR code, approved outside the console", async () => {
    const api = installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add a passkey" }));
    const link = await within(dialog).findByRole("link", { name: /enroll#/ });
    expect(link).toHaveAttribute("href", "https://cf.example.net/enroll#00112233445566778899aabbccddeeff");
    expect(within(dialog).getByRole("img", { name: /QR code/ })).toHaveAttribute("src", expect.stringMatching(/^data:image\/svg\+xml/));
    expect(dialog).toHaveTextContent(/5 minutes/);
    expect(dialog).toHaveTextContent(/menu bar/);
    expect(api.calls.filter((c) => c.path === "/api/passkeys/enroll")).toHaveLength(1);
  });
});

describe("signing in at the Internet level", () => {
  it("sends a device whose passkey session ended to sign in again", async () => {
    vi.spyOn(page, "protocol").mockReturnValue("https:");
    const api = installFakeApi({ repos: [widgets] });
    api.signIn = "/login";
    window.history.replaceState(null, "", "/");
    render(<App />);
    const link = await screen.findByRole("link", { name: /sign in with your passkey/i });
    expect(link).toHaveAttribute("href", "/login");
    expect(api.calls[0]).toMatchObject({ path: "/api/state", token: null });
  });

  it("sends nothing without a token over http, where no passkey session can exist", async () => {
    const api = installFakeApi({ repos: [widgets] });
    api.signIn = "/login";
    window.history.replaceState(null, "", "/");
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/open the link Code Factory printed/i);
    expect(screen.queryByRole("link", { name: /sign in with your passkey/i })).not.toBeInTheDocument();
    expect(api.calls).toEqual([]);
  });

  it("keeps the Passkeys dialog and its enrollment link as the screen's width moves the chip", async () => {
    const resize = screenWidth(1280);
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add a passkey" }));
    const link = await within(dialog).findByRole("link", { name: /enroll#/ });
    resize(800);
    expect(link).toBeVisible();
    resize(1280);
    expect(link).toBeVisible();
  });
});
