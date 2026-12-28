import { page } from "./token";

// NoAnswer is what the console shows in place of everything else when Code Factory doesn't answer: on the Mac's own
// console (a loopback address), that it isn't running; on another device, that it can't be reached, and what may be why,
// as the page can't tell. The service worker (web/public/sw.js) says the same, in the same words, when the console's page
// itself can't be loaded.
export function NoAnswer() {
  if (onLoopback()) {
    return (
      <div role="status" className="no-answer">
        <p>Code Factory isn&apos;t running. Open it from Applications to continue.</p>
      </div>
    );
  }
  return (
    <div role="status" className="no-answer">
      <h2>Can&apos;t reach Code Factory</h2>
      <p>The Mac may be asleep or offline, Code Factory may not be running there, or this device may be offline.</p>
    </div>
  );
}

const onLoopback = () => /^(localhost|127(\.\d+){3}|\[::1\])$/.test(page.hostname());
