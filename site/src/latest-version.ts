// The latest-version label on the Install page: read in the browser from the public homebrew-tap's latest release, so the site
// never needs redeploying for a release (ADR 0004). Any failure (network, rate limit, no release, bad JSON) leaves the
// label hidden and throws nothing.
const LATEST_RELEASE = "https://api.github.com/repos/Cloud-Code-Factory/homebrew-tap/releases/latest";

export async function showLatestVersion(label: HTMLElement, fetchFn: typeof fetch = fetch): Promise<void> {
  try {
    const res = await fetchFn(LATEST_RELEASE, { headers: { Accept: "application/vnd.github+json" } });
    if (!res.ok) return;
    const release: unknown = await res.json();
    const tag = (release as { tag_name?: unknown } | null)?.tag_name;
    if (typeof tag !== "string" || tag === "") return;
    label.textContent = tag;
    label.hidden = false;
  } catch {
    // No label.
  }
}
