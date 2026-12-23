import { useEffect, useState } from "react";
import { getPush, pushOff, pushOn, type PushStatus } from "./api";
import { HomeScreenSteps } from "./Install";
import { errorMessage } from "./Pending";
import { browserPush, pushSupport } from "./webPush";

// PushNotifications is a device's own push notifications (ADR 0008), in Settings' Remote access tab: shown only on a
// device that came through the Internet level with a passkey (remote.push), where it turns them on or off for this
// device. On an iPhone or iPad outside the Home Screen app it shows how to add the console there instead, since only
// that app can get them.
export function PushNotifications() {
  const support = pushSupport();
  const [status, setStatus] = useState<PushStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  useEffect(() => {
    if (support !== "supported") return;
    browserPush
      .endpoint()
      .then(getPush)
      .then(setStatus, (err: unknown) => setProblem(errorMessage(err)));
  }, [support]);

  const turn = async (on: boolean) => {
    if (!status) return;
    setBusy(true);
    setProblem("");
    try {
      if (on) {
        await pushOn(await browserPush.subscribe(status.publicKey));
      } else {
        const endpoint = await browserPush.endpoint();
        await browserPush.unsubscribe();
        if (endpoint) await pushOff(endpoint);
      }
      setStatus({ ...status, on });
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-labelledby="settings-push" className="push-notifications">
      <h3 id="settings-push">Push notifications</h3>
      <p>
        Get the Mac's notifications on this device too: when a job or a Claude terminal needs you, when a job
        fails, and when a new device signs in. A tap opens the console at the job or terminal.
      </p>
      {support === "add-to-home-screen" && (
        <HomeScreenSteps then={<li>Open Code Factory from the Home Screen, sign in, and turn notifications on here.</li>} />
      )}
      {support === "unsupported" && <p>This browser can't get push notifications.</p>}
      {support === "supported" && status && (
        <p>
          {status.on ? "On for this device. " : ""}
          <button type="button" disabled={busy} onClick={() => void turn(!status.on)}>
            {status.on ? "Turn off notifications" : "Turn on notifications"}
          </button>
        </p>
      )}
      {problem && <p role="alert">{problem}</p>}
    </section>
  );
}
