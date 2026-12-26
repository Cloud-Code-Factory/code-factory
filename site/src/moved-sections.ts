// The docs sections that moved to another page: each one's old address and its new one, a page alone when the section
// became the page. Links to the old addresses are in consoles already installed, bookmarks and past release notes, so
// an entry stays for good; if its section moves again, change where it leads. Every heading of a moved section gets an
// entry, sub-headings too. The old page also links to the new one in its text, for a visitor without JavaScript.
export const movedSections: Record<string, string> = {
  "/docs/remote-access/#a-wall-display": "/docs/wall-display/",
  "/docs/remote-access/#creating-and-opening-the-display-link": "/docs/wall-display/#creating-and-opening-the-display-link",
  "/docs/remote-access/#replacing-and-revoking-it": "/docs/wall-display/#replacing-and-revoking-it",
  "/docs/remote-access/#on-a-worker-from-settings": "/docs/wall-display/#on-a-worker-from-settings",
  "/docs/remote-access/#on-a-raspberry-pi-by-hand": "/docs/wall-display/#on-a-raspberry-pi-by-hand",
};

// Whether any section moved from the page at this path.
export function hasMovedSections(path: string): boolean {
  return Object.keys(movedSections).some((from) => from.startsWith(`${path}#`));
}

type Visit = Pick<Window, "addEventListener"> & { location: Pick<Location, "pathname" | "hash" | "replace"> };

// Takes a visitor who comes to an old page with a moved section's anchor to its new address. The browser does it, since
// a server never sees the anchor. The old address is replaced in the history, so Back doesn't return to it.
export function forwardMovedSection(sections: Record<string, string>, visit: Visit): void {
  const forward = () => {
    const to = sections[visit.location.pathname + visit.location.hash];
    if (to) visit.location.replace(to);
  };
  forward();
  visit.addEventListener("hashchange", forward);
}
