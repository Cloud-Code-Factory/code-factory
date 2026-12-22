import { useCallback, useEffect, useId, useRef, useState } from "react";
import {
  addPasskey,
  type Enrollment,
  listPasskeys,
  type Passkey,
  type RemoteStatus,
  revokePasskey,
  signOutPasskeyDevices,
} from "./api";
import { Modal } from "./Modal";
import { token } from "./token";

// RemoteChip says remote access is on, and at which level, on every device: this machine's console and a remote one
// alike. It sits in the header, so it shows at a glance on every screen without taking a row from the console. On this
// machine's console it opens a popover with the remote link and its QR code: a page of the server's own, opened in a
// new tab, which the API never carries (the page's scripts never see the remote token). The link carries the local
// token in its query, which the server asks for there: another process on this machine can't open it. While the
// Internet level is on, the popover also offers this machine's passkeys (ADR 0005). On a remote device there is
// nothing more to show, so the chip is a plain label.
export function RemoteChip({ remote }: { remote: RemoteStatus }) {
  const [open, setOpen] = useState(false);
  const [passkeys, setPasskeys] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const id = useId();
  const sentence = `Remote access is on: ${remote.level}.`;
  const name = `Remote access: ${remote.level}`;

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    const onDown = (e: MouseEvent) => {
      if (wrap.current && !wrap.current.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open]);

  const label = (
    <>
      <span className="remote-chip-dot" aria-hidden="true">
        ●
      </span>
      <span>
        Remote<span className="remote-chip-level">: {remote.level}</span>
      </span>
    </>
  );

  if (remote.remote) {
    return (
      <span role="note" aria-label={name} title={sentence} className="remote-chip">
        {label}
      </span>
    );
  }
  return (
    <div className="remote-chip-wrap" ref={wrap}>
      <button
        ref={button}
        type="button"
        className="remote-chip"
        aria-label={name}
        title={sentence}
        aria-expanded={open}
        aria-controls={`${id}-popover`}
        onClick={() => setOpen((o) => !o)}
      >
        {label}
      </button>
      {open && (
        <div id={`${id}-popover`} className="remote-popover">
          <p>{sentence}</p>
          <p>
            <a href={`/remote-link?token=${token() ?? ""}`} target="_blank" rel="noopener noreferrer">
              Show the remote link and its QR code
            </a>
          </p>
          {remote.internet && (
            <p className="remote-popover-actions">
              <button
                type="button"
                onClick={() => {
                  setOpen(false);
                  setPasskeys(true);
                }}
              >
                Passkeys
              </button>
            </p>
          )}
        </div>
      )}
      {remote.internet && (
        <Modal open={passkeys} onClose={() => setPasskeys(false)} title="Passkeys">
          <Passkeys cloudAvailable={remote.cloudAvailable} onClose={() => setPasskeys(false)} />
        </Modal>
      )}
    </div>
  );
}

// Passkeys is the public level's (Internet or Relay) passkeys on this machine's console: listed and revoked here, each with the devices
// that get its push notifications (a synced passkey signs in on several), and Add a passkey's enrollment link. Approving a device is the menu bar's and the CLI's only: a page that could approve one could let
// a device of its own in. Its text mentions the Relay level only with cloudAvailable.
export function Passkeys({ cloudAvailable, onClose }: { cloudAvailable: boolean; onClose: () => void }) {
  const [list, setList] = useState<{ hostname: string; passkeys: Passkey[] } | null>(null);
  const [enrollment, setEnrollment] = useState<Enrollment | null>(null);
  const [problem, setProblem] = useState("");
  const load = useCallback(() => {
    listPasskeys().then(setList, (err: unknown) => setProblem(String(err)));
  }, []);
  useEffect(load, [load]);
  const add = () => {
    setProblem("");
    addPasskey().then(setEnrollment, (err: unknown) => setProblem(String(err)));
  };
  const revoke = (id: string) => {
    setProblem("");
    revokePasskey(id).then(load, (err: unknown) => setProblem(String(err)));
  };
  const signOutDevices = (id: string) => {
    setProblem("");
    signOutPasskeyDevices(id).then(load, (err: unknown) => setProblem(String(err)));
  };
  return (
    <div className="passkeys">
      <p>
        {cloudAvailable
          ? "At the Internet level and the Relay level a device signs in with a passkey. Passkeys belong to the hostname: if the hostname changes, or you switch between those levels, the old ones stop working and each device adds one again."
          : "At the Internet level a device signs in with a passkey. Passkeys belong to the hostname: if the hostname changes, the old ones stop working and each device adds one again."}
      </p>
      {list && list.passkeys.length === 0 && <p>No passkeys yet: add one from the device that should sign in.</p>}
      {list && list.passkeys.length > 0 && (
        <ul>
          {list.passkeys.map((p) => (
            <li key={p.id} aria-label={p.name}>
              <b>{p.name}</b> <span className="muted">({p.address})</span>
              <br />
              {!p.approved && (
                <>
                  Waiting for approval: approve or deny it in the menu bar's Passkeys, or run{" "}
                  <code>code-factory remote approve {p.id}</code>.{" "}
                </>
              )}
              {p.approved && !p.current && <>Made for {p.hostname}: it no longer signs in. </>}
              {p.approved && p.current && (
                <>
                  Added {new Date(p.added).toLocaleDateString()}, last used{" "}
                  {p.lastUsed ? new Date(p.lastUsed).toLocaleString() : "never"}.{" "}
                </>
              )}
              <button type="button" onClick={() => revoke(p.id)}>
                Revoke
              </button>
              {p.approved && (
                <>
                  {" "}
                  <button
                    type="button"
                    title="End every session of this passkey and turn off its devices' push notifications; the passkey stays"
                    onClick={() => signOutDevices(p.id)}
                  >
                    Sign out its devices
                  </button>
                </>
              )}
              {p.push.length > 0 && (
                <>
                  <br />
                  Push notifications go to:
                  <ul aria-label="Devices that get push notifications">
                    {p.push.map((d, i) => (
                      <li key={i}>
                        {d.device
                          ? `${d.device}${d.added ? `, since ${new Date(d.added).toLocaleDateString()}` : ""}`
                          : "A device that turned them on before Code Factory kept device names"}
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      {enrollment && (
        <div className="enrollment">
          <p>
            Open this on the device that should get a passkey, or scan it. It works once, for 5 minutes, and replaces any
            link made before. Then approve the device in the menu bar's Passkeys, or with{" "}
            <code>code-factory remote approve</code>.
          </p>
          <img className="qr" alt="QR code of the enrollment link" src={`data:image/svg+xml;utf8,${encodeURIComponent(enrollment.qr)}`} />
          <p className="link">
            <a href={enrollment.link} target="_blank" rel="noopener noreferrer">
              {enrollment.link}
            </a>
          </p>
        </div>
      )}
      {problem && <p role="alert">{problem}</p>}
      <div className="actions modal-actions">
        <button type="button" onClick={add}>
          Add a passkey
        </button>
        <button type="button" onClick={onClose}>
          Close
        </button>
      </div>
    </div>
  );
}
