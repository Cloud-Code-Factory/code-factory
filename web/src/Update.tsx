import { useState } from "react";
import type { VersionInfo } from "./api";

// shown is whether the update banner shows: a newer release is out, or an upgrade is under way or failed.
export function updateShown(u: VersionInfo): boolean {
  return u.newer || u.upgrade.state !== "idle";
}

// v is a version as the banner writes it: v1.2.3 (a tag has the v already).
function v(version: string): string {
  return /^[0-9]/.test(version) ? `v${version}` : version;
}

// UpdateBanner says a newer code-factory is out, with its release notes. On a cask install (on this machine's
// console) it offers Update, which runs brew upgrade and restarts code-factory; otherwise it gives the command. The
// upgrade's states: running, failed (brew's output, which only the Mac's
// console gets, and Try again), restarting.
export function UpdateBanner({ info, onUpdate }: { info: VersionInfo; onUpdate: () => Promise<void> }) {
  const [asking, setAsking] = useState(false);
  const state = info.upgrade.state;
  const update = async () => {
    setAsking(true);
    try {
      await onUpdate();
    } finally {
      setAsking(false);
    }
  };
  if (state === "restarting") {
    return (
      <div role="note" aria-label="Update" className="update-banner">
        Updated: Code Factory is restarting. The console comes back once it's running again.
      </div>
    );
  }
  return (
    <div role="note" aria-label="Update" className="update-banner">
      {info.latest && (
        <>
          Code Factory {v(info.latest)} is available (you have {v(info.current)}).{" "}
        </>
      )}
      {info.url && (
        <a href={info.url} target="_blank" rel="noopener noreferrer">
          Release notes
        </a>
      )}{" "}
      {info.updatable ? (
        <button type="button" className="primary" disabled={asking || state === "running"} onClick={() => void update()}>
          {state === "running" ? "Updating…" : state === "failed" ? "Try again" : "Update"}
        </button>
      ) : (
        <>
          Upgrade with <code>{info.command}</code>
        </>
      )}
      {state === "failed" && (
        <>
          <p>
            The update failed; Code Factory carries on with this version.{" "}
            {info.upgrade.output ? "Brew said:" : "The Mac's console says why."}
          </p>
          {info.upgrade.output && <pre className="update-output">{info.upgrade.output}</pre>}
        </>
      )}
    </div>
  );
}
