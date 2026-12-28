// The console's access token. Code Factory's console link carries it in the fragment
// (`#token=<hex>`, maybe followed by `&/<route>`), which never reaches the server, so the page
// moves it into storage and sends it with every API call.

const KEY = "code-factory.token";

// The whole fragment: `#token=` then 32 to 128 lowercase hex characters, then an optional route.
const LINK = /^#token=([0-9a-f]{32,128})(?:&(\/.*))?$/;

// page is the seam for what jsdom can't do: tests spy on its methods.
export const page: { protocol(): string; hostname(): string; go(url: string): void } = {
  protocol() {
    return window.location.protocol;
  },
  hostname() {
    return window.location.hostname;
  },
  go(url: string) {
    window.location.assign(url);
  },
};

// takeToken moves a link's token into storage and takes it out of the address, keeping any route.
export function takeToken(): void {
  const match = LINK.exec(window.location.hash);
  if (!match) return;
  const [, found, route] = match;
  try {
    window.localStorage.setItem(KEY, found!);
  } catch {
    // Storage off or private mode: the address is still cleaned below.
  }
  const { pathname, search } = window.location;
  window.history.replaceState(window.history.state, "", pathname + search + (route ? `#${route}` : ""));
}

// token is the stored token, or null when there is none or storage can't be read.
export function token(): string | null {
  try {
    return window.localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

// passkeySessionMayExist: over https (Internet-level remote access) a passkey session cookie may
// stand in for the token.
export function passkeySessionMayExist(): boolean {
  return page.protocol() === "https:";
}
