import { describe, expect, it, vi } from "vitest";
import { page, passkeySessionMayExist, takeToken, token } from "./token";

const T = "0123456789abcdef".repeat(4);

function open(address: string) {
  window.history.replaceState(null, "", address);
}

describe("takeToken", () => {
  it("stores the link's token and leaves no fragment", () => {
    open(`/?a=1#token=${T}`);
    takeToken();
    expect(token()).toBe(T);
    expect(window.location.hash).toBe("");
    expect(window.location.pathname + window.location.search).toBe("/?a=1");
  });

  it("keeps the route that follows the token", () => {
    open(`/#token=${T}&/job/abc`);
    takeToken();
    expect(token()).toBe(T);
    expect(window.location.hash).toBe("#/job/abc");
  });

  it("leaves a fragment that isn't a token link alone", () => {
    for (const hash of ["#/settings", "#token=ABCDEF0123456789ABCDEF0123456789", "#token=abc", `#token=${"a".repeat(129)}`, `#token=${T}&settings`]) {
      open(`/${hash}`);
      takeToken();
      expect(token()).toBeNull();
      expect(window.location.hash).toBe(hash);
    }
  });

  it("still cleans the address when storage refuses", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("storage off");
    });
    open(`/#token=${T}`);
    takeToken();
    expect(window.location.hash).toBe("");
  });
});

describe("token", () => {
  it("is null when storage throws", () => {
    window.localStorage.setItem("code-factory.token", T);
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("storage off");
    });
    expect(token()).toBeNull();
  });
});

describe("passkeySessionMayExist", () => {
  it("only over https", () => {
    expect(passkeySessionMayExist()).toBe(false);
    vi.spyOn(page, "protocol").mockReturnValue("https:");
    expect(passkeySessionMayExist()).toBe(true);
  });
});
