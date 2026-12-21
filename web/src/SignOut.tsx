import { useState } from "react";
import { pushOff, signOut } from "./api";
import { errorMessage } from "./Pending";
import { page } from "./token";
import { browserPush } from "./webPush";

// SignOut is Sign out on a device at the Internet level, in Settings' Remote access tab (shown only there: the LAN
// level and this machine's console have no passkey session to end). It turns this browser's push notifications off
// first, if they are on, since a signed-out device shouldn't keep getting them; a failure there doesn't stop the
// sign-out. Then the session ends and the page goes to the sign-in page, where the passkey signs in again at once.
export function SignOut() {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  const go = async () => {
    setBusy(true);
    setProblem("");
    try {
      const endpoint = await browserPush.endpoint();
      if (endpoint) {
        await browserPush.unsubscribe();
        await pushOff(endpoint);
      }
    } catch {
      /* the session ends anyway; its passkey's push notifications go when it is revoked */
    }
    try {
      await signOut();
      page.go("/login");
    } catch (err: unknown) {
      setProblem(errorMessage(err));
      setBusy(false);
    }
  };

  return (
    <section aria-labelledby="settings-sign-out" className="sign-out">
      <h3 id="settings-sign-out">This device</h3>
      <p>Signed in with a passkey. Sign out ends this device's session; the passkey stays, and signs in again.</p>
      <p>
        <button type="button" disabled={busy} onClick={() => void go()}>
          Sign out
        </button>
      </p>
      {problem && <p role="alert">{problem}</p>}
    </section>
  );
}
