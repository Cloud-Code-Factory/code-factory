import { type ReactNode, useState, useSyncExternalStore } from "react";
import {
  type ConsoleLevel,
  dismissInstallBanner,
  type InstallSupport,
  installBannerDismissed,
  installSupport,
  installVersion,
  promptInstall,
  subscribeInstall,
} from "./webInstall";

// useInstallSupport is installSupport(level), drawn again when the browser offers its install prompt or the console is
// installed.
export function useInstallSupport(level: ConsoleLevel): InstallSupport {
  useSyncExternalStore(subscribeInstall, installVersion);
  return installSupport(level);
}

// HomeScreenSteps are the iPhone and iPad's steps to add the console to the Home Screen, in Safari: the one source of
// them, for the install suggestion and for push notifications (which an iPhone gets only in the Home Screen app).
// then is any step after those.
export function HomeScreenSteps({ then }: { then?: ReactNode }) {
  return (
    <ol>
      <li>
        Tap <b>Share</b> in Safari's toolbar.
      </li>
      <li>
        Tap <b>Add to Home Screen</b>, then <b>Add</b>.
      </li>
      {then}
    </ol>
  );
}

// DockSteps are Safari's steps on macOS (Sonoma or later) to add the console to the Dock.
function DockSteps() {
  return (
    <ol>
      <li>
        In Safari's menu bar, choose <b>File</b> › <b>Add to Dock</b>.
      </li>
      <li>
        Click <b>Add</b>.
      </li>
    </ol>
  );
}

// What installing gives, as the banner and the Settings section say it.
function why(support: InstallSupport): string {
  if (support === "ios-home-screen") {
    return "Add the console to your Home Screen: it opens on its own, without Safari's toolbar, and it's what lets this device get push notifications.";
  }
  if (support === "safari-mac") return "Add the console to your Dock: it opens on its own, as an app, without Safari's toolbar.";
  return "Install the console as an app: it opens on its own, from the Dock or the Home Screen, without the browser's toolbar.";
}

// InstallHow is the Install button (Chrome, Edge) or the written steps (Safari) for support.
function InstallHow({ support }: { support: InstallSupport }) {
  const [busy, setBusy] = useState(false);
  if (support === "prompt") {
    const install = async () => {
      setBusy(true);
      try {
        await promptInstall();
      } finally {
        setBusy(false);
      }
    };
    return (
      <button type="button" className="primary" disabled={busy} onClick={() => void install()}>
        Install
      </button>
    );
  }
  if (support === "safari-mac") return <DockSteps />;
  if (support === "ios-home-screen") return <HomeScreenSteps />;
  return null;
}

const offered = (s: InstallSupport) => s === "prompt" || s === "safari-mac" || s === "ios-home-screen";

// InstallBanner suggests installing the console, at the top of the console, wherever this browser can install it (not
// at the LAN level, not in the installed app, not in a browser that can't). Its ✕ closes it for good on this browser;
// Settings › Remote access still offers it.
export function InstallBanner({ level }: { level: ConsoleLevel }) {
  const support = useInstallSupport(level);
  const [dismissed, setDismissed] = useState(installBannerDismissed);
  if (dismissed || !offered(support)) return null;
  const close = () => {
    dismissInstallBanner();
    setDismissed(true);
  };
  return (
    <div role="note" aria-label="Install the console" className="install-banner">
      <button type="button" className="icon-button install-close" aria-label="Don't suggest installing again" title="Close" onClick={close}>
        ✕
      </button>
      <p>{why(support)}</p>
      <InstallHow support={support} />
    </div>
  );
}

// InstallSection is Settings' lasting place to install the console, for a browser that can (the banner's offer, after
// its ✕ too), and says so when the console already runs as the installed app. Nothing at the LAN level or in a
// browser that can't install it.
export function InstallSection({ level }: { level: ConsoleLevel }) {
  const support = useInstallSupport(level);
  if (support === "none") return null;
  return (
    <section aria-labelledby="settings-install" className="install-console">
      <h3 id="settings-install">Install the console</h3>
      {support === "installed" ? (
        <p>The console is installed as an app on this device: open it from the Dock or the Home Screen.</p>
      ) : (
        <>
          <p>{why(support)}</p>
          <InstallHow support={support} />
        </>
      )}
    </section>
  );
}
