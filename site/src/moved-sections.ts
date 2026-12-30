// The docs sections that moved, nearly all to another page: each one's old address and its new one, a page alone when the section
// became the page. Links to the old addresses are in consoles already installed, bookmarks and past release notes, so
// an entry stays for good; if its section moves again, change where it leads. Every heading of a moved section gets an
// entry, sub-headings too. The old page also links to the new one in its text, for a visitor without JavaScript.
export const movedSections: Record<string, string> = {
  "/docs/remote-access/#a-wall-display": "/docs/wall-display/",
  "/docs/remote-access/#creating-and-opening-the-display-link": "/docs/wall-display/#creating-and-opening-the-display-link",
  "/docs/remote-access/#replacing-and-revoking-it": "/docs/wall-display/#replacing-and-revoking-it",
  "/docs/remote-access/#on-a-worker-from-settings": "/docs/wall-display/#on-a-worker-from-settings",
  "/docs/remote-access/#on-a-raspberry-pi-by-hand": "/docs/wall-display/#on-a-raspberry-pi-by-hand",
  "/docs/remote-access/#without-port-forwarding-a-cloudflare-tunnel": "/docs/cloudflare-tunnel/",
  "/docs/remote-access/#why-it-works": "/docs/cloudflare-tunnel/#why-it-works",
  "/docs/remote-access/#what-to-know-about-a-tunnel": "/docs/cloudflare-tunnel/#what-to-know-about-a-tunnel",
  "/docs/remote-access/#behind-a-tunnel-trusting-x-forwarded-for": "/docs/cloudflare-tunnel/#behind-a-tunnel-trusting-x-forwarded-for",
  // Two sections that said the same, made one.
  "/docs/remote-access/#changing-the-hostname": "/docs/remote-access/#passkeys-when-the-hostname-or-port-changes",
  "/docs/remote-access/#the-relay-level": "/docs/code-factory-cloud/#the-relay-level",
  "/docs/remote-access/#what-it-needs": "/docs/code-factory-cloud/#what-it-needs",
  "/docs/remote-access/#signing-in-to-code-factory-cloud": "/docs/code-factory-cloud/#signing-in-to-code-factory-cloud",
  // The second "Turning it on" of the page; the first is still there.
  "/docs/remote-access/#turning-it-on-1": "/docs/code-factory-cloud/#turning-it-on",
  "/docs/remote-access/#its-status-and-its-link": "/docs/code-factory-cloud/#its-status-and-its-link",
  "/docs/remote-access/#the-relay-cant-read-your-traffic": "/docs/code-factory-cloud/#the-relay-cant-read-your-traffic",
  "/docs/remote-access/#compared-with-forwarding-a-port": "/docs/code-factory-cloud/#compared-with-forwarding-a-port",
  "/docs/workers/#cloud-workers": "/docs/code-factory-cloud/#cloud-workers",
  "/docs/workers/#add-a-cloud-worker": "/docs/code-factory-cloud/#add-a-cloud-worker",
  "/docs/workers/#billing-usage-and-the-spend-cap": "/docs/code-factory-cloud/#billing-usage-and-the-spend-cap",
  "/docs/workers/#the-code-factory-github-app": "/docs/code-factory-cloud/#the-code-factory-github-app",
  "/docs/workers/#cloud-workers-and-your-own-machines": "/docs/code-factory-cloud/#cloud-workers-and-your-own-machines",
  "/docs/workers/#how-code-factory-reaches-a-cloud-worker": "/docs/code-factory-cloud/#how-code-factory-reaches-a-cloud-worker",
  "/docs/workers/#add-a-worker": "/docs/add-a-worker/",
  "/docs/workers/#the-setup-checklist": "/docs/add-a-worker/#the-setup-checklist",
  "/docs/workers/#the-suggested-numbers": "/docs/add-a-worker/#the-suggested-numbers",
  "/docs/workers/#test-capacity": "/docs/add-a-worker/#test-capacity",
  "/docs/workers/#test-this-mac": "/docs/add-a-worker/#test-this-mac",
  "/docs/workers/#install-the-tools": "/docs/add-a-worker/#install-the-tools",
  "/docs/workers/#use-an-ssh-alias-instead": "/docs/add-a-worker/#use-an-ssh-alias-instead",
  "/docs/workers/#what-a-worker-needs": "/docs/add-a-worker/#what-a-worker-needs",
  "/docs/workers/#set-up-a-worker-by-hand": "/docs/add-a-worker/#set-up-a-worker-by-hand",
  "/docs/workers/#1-turn-on-ssh-on-the-worker": "/docs/add-a-worker/#1-turn-on-ssh-on-the-worker",
  "/docs/workers/#2-add-it-in-the-console": "/docs/add-a-worker/#2-add-it-in-the-console",
  "/docs/workers/#3-install-the-tools-on-the-worker": "/docs/add-a-worker/#3-install-the-tools-on-the-worker",
  "/docs/workers/#4-sign-in-on-the-worker": "/docs/add-a-worker/#4-sign-in-on-the-worker",
  "/docs/workers/#5-check-it-and-finish": "/docs/add-a-worker/#5-check-it-and-finish",
  "/docs/workers/#a-suggestion-after-real-jobs": "/docs/add-a-worker/#a-suggestion-after-real-jobs",
  "/docs/workers/#from-the-cli": "/docs/add-a-worker/#from-the-cli",
  "/docs/workers/#which-jobs-run-on-a-worker": "/docs/where-jobs-run/#which-jobs-run-on-a-worker",
  "/docs/workers/#tools-a-repo-needs": "/docs/where-jobs-run/#tools-a-repo-needs",
  "/docs/workers/#docker-on-a-worker": "/docs/where-jobs-run/#docker-on-a-worker",
  "/docs/workers/#slots-on-each-machine": "/docs/where-jobs-run/#slots-on-each-machine",
  "/docs/workers/#where-auto-puts-a-job": "/docs/where-jobs-run/#where-auto-puts-a-job",
  "/docs/workers/#when-jobs-wait-for-a-worker": "/docs/where-jobs-run/#when-no-machine-can-take-a-job",
  "/docs/where-jobs-run/#when-jobs-wait-for-a-worker": "/docs/where-jobs-run/#when-no-machine-can-take-a-job",
  "/docs/workers/#memory-pause-on-each-machine": "/docs/where-jobs-run/#memory-pause-on-each-machine",
  "/docs/workers/#start-by-hand": "/docs/where-jobs-run/#start-by-hand",
  "/docs/workers/#jobs-on-a-worker": "/docs/where-jobs-run/#jobs-on-a-worker",
  "/docs/workers/#github-on-a-worker": "/docs/worker-sign-ins/#github-on-a-worker",
  "/docs/workers/#sign-in-with-a-token": "/docs/worker-sign-ins/#sign-in-with-a-token",
  "/docs/workers/#repos-it-cant-push-to": "/docs/worker-sign-ins/#repos-it-cant-push-to",
  "/docs/workers/#accounts-on-a-worker": "/docs/worker-sign-ins/#accounts-on-a-worker",
  "/docs/workers/#what-a-worker-holds": "/docs/worker-sign-ins/#what-a-worker-holds",
  "/docs/workers/#the-list-of-machines": "/docs/worker-troubleshooting/#the-list-of-machines",
  "/docs/workers/#problems-and-warnings": "/docs/worker-troubleshooting/#needs-you",
  "/docs/workers/#when-a-worker-cant-be-reached": "/docs/worker-troubleshooting/#when-a-worker-cant-be-reached",
  "/docs/workers/#a-worker-you-can-reach-from-a-terminal": "/docs/worker-troubleshooting/#no-route-to-host-but-ssh-works-in-a-terminal",
  "/docs/workers/#readiness": "/docs/worker-troubleshooting/#readiness",
  "/docs/workers/#outdated-encryption": "/docs/worker-troubleshooting/#outdated-encryption",
  "/docs/workers/#keychain-locked-macos-workers": "/docs/worker-troubleshooting/#keychain-locked-macos-workers",
  "/docs/workers/#fly-sprites": "/docs/fly-sprites/",
  "/docs/workers/#a-sprite-stays-awake-while-it-has-jobs": "/docs/fly-sprites/#a-sprite-stays-awake-while-it-has-jobs",
  "/docs/workers/#set-up-a-sprite-as-a-worker": "/docs/fly-sprites/#set-up-a-sprite-as-a-worker",
  "/docs/faq/#a-cloud-worker-takes-no-jobs": "/docs/code-factory-cloud/#a-cloud-worker-takes-no-jobs",
  "/docs/concepts/jobs/#the-side-panel": "/docs/using-the-console/#the-side-panel",
  "/docs/concepts/jobs/#the-desktops-windows": "/docs/using-the-console/#the-desktops-windows",
  "/docs/concepts/jobs/#on-a-phone": "/docs/using-the-console/#on-a-phone",
  "/docs/concepts/jobs/#typing-on-a-phone": "/docs/using-the-console/#typing-on-a-phone",
  "/docs/concepts/jobs/#reading-on-a-phone": "/docs/using-the-console/#reading-on-a-phone",
  "/docs/concepts/jobs/#adding-images-to-a-claude-window": "/docs/using-the-console/#adding-images-to-a-claude-window",
  "/docs/concepts/jobs/#open-in-claude": "/docs/using-the-console/#open-in-claude",
  "/docs/concepts/jobs/#resource-use": "/docs/using-the-console/#resource-use",
  "/docs/concepts/jobs/#blank-terminals": "/docs/concepts/terminals/#blank-terminals",
  "/docs/concepts/jobs/#review-terminals": "/docs/concepts/terminals/#review-terminals",
  "/docs/concepts/jobs/#when-a-claude-terminal-needs-you": "/docs/concepts/terminals/#when-a-claude-terminal-needs-you",
  "/docs/concepts/jobs/#blank-terminals-on-a-worker": "/docs/concepts/terminals/#terminals-on-a-worker",
  "/docs/remote-access/#push-notifications": "/docs/using-the-console/#push-notifications",
  "/docs/remote-access/#installing-the-console": "/docs/using-the-console/#installing-the-console",
  "/docs/remote-access/#turning-them-on": "/docs/using-the-console/#turning-them-on",
  "/docs/remote-access/#how-theyre-sent": "/docs/using-the-console/#how-theyre-sent",
  "/docs/remote-access/#why-not-at-the-lan-level": "/docs/using-the-console/#why-not-at-the-lan-level",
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
