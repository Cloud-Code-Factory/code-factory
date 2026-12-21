// reloadPage loads the page again: after an upgrade, for the new version's page. A module of its own so tests can
// stand in for it.
export function reloadPage(): void {
  window.location.reload();
}
