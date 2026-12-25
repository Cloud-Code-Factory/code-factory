// The display token, kept apart from the console's (token.ts), so opening a display link in a browser that is signed in
// to the console leaves it signed in.
const KEY = "code-factory.display-token";
const LINK = /^#token=([0-9a-f]{32,128})$/;

// takeDisplayToken is the display token: from the address when it was opened with a display link, which is then stored
// and taken out of the address, else the stored one; null when there is none. Where storage is off the address keeps
// it, so a reload still finds it.
export function takeDisplayToken(): string | null {
  const found = LINK.exec(window.location.hash)?.[1];
  try {
    if (!found) return window.localStorage.getItem(KEY);
    window.localStorage.setItem(KEY, found);
  } catch {
    return found ?? null;
  }
  window.history.replaceState(null, "", window.location.pathname);
  return found;
}

// dropDisplayToken forgets token, which the Mac refused, so a reload doesn't send it again. A newer one, stored by a new
// display link opened in another tab, stays.
export function dropDisplayToken(token: string): void {
  try {
    if (window.localStorage.getItem(KEY) === token) window.localStorage.removeItem(KEY);
  } catch {
    // Storage is off: there is nothing stored.
  }
  if (LINK.exec(window.location.hash)?.[1] === token) window.history.replaceState(null, "", window.location.pathname);
}
