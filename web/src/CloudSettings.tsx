import { useEffect, useState } from "react";
import { type CloudAccount, type CloudApp, type CloudStatus, getCloud, signInToCloud, signOutOfCloud } from "./api";
import { Cost } from "./Cost";
import { Actions } from "./Field";
import { errorMessage } from "./Pending";
import { dollars, thisMonth } from "./money";
import { CLOUD_WORKER_SETUP_DOCS } from "./workersDocs";

const POLL_MS = 1000; // how often a sign-in under way is checked on
const REFRESH_MS = 30_000; // how often the account is read again while signed in

// Code Factory Cloud's status page. Fixed here, not read from Code Factory Cloud, which may be what is down.
const STATUS_PAGE = "https://status.codefactory.cloud";

// Cloud is the Mac's Code Factory Cloud account as Settings keeps it (useCloud): its status, null until read, and why it
// couldn't be.
export interface Cloud {
  status: CloudStatus | null;
  problem: string;
  setStatus: (s: CloudStatus) => void;
}

// useCloud reads the Mac's Code Factory Cloud status while on (Settings is open on the Mac's console), from the first
// tab that needs it (needed), and forgets it when off, so reopening Settings reads it again. A sign-in under way is
// checked on until it is done, denied or expired, and a signed-in account, with cloud workers' usage and the spend cap,
// is read again now and then.
export function useCloud(on: boolean, needed: boolean): Cloud {
  const [status, setStatus] = useState<CloudStatus | null>(null);
  const [problem, setProblem] = useState("");
  const [asked, setAsked] = useState(false);
  if (asked !== (on && (asked || needed))) setAsked(!asked);
  useEffect(() => {
    if (!asked) return;
    let gone = false;
    getCloud().then((s) => !gone && setStatus(s), (err: unknown) => !gone && setProblem(errorMessage(err)));
    return () => {
      gone = true;
      setStatus(null);
      setProblem("");
    };
  }, [asked]);
  const every = !asked ? 0 : status?.signIn?.state === "pending" ? POLL_MS : status?.signedIn ? REFRESH_MS : 0;
  useEffect(() => {
    if (!every) return;
    let gone = false;
    const t = setInterval(() => getCloud().then((s) => !gone && setStatus(s), () => {}), every);
    return () => {
      gone = true;
      clearInterval(t);
    };
  }, [every]);
  return { status, problem, setStatus };
}

// CloudSettings is Settings' Cloud tab, on the Mac's console (a remote device can't link the Mac to an account, and
// its API refuses these calls: it has RemoteCloudSettings). Until signed in: what is paid, and Sign in with GitHub's device
// flow (its code shown and its page opened), with the name a sign-in sends for this Mac. Signed in: the account as compact
// rows (AccountRows). In every state, last, a link to the status page. Settings keeps the status (useCloud), so Remote
// access follows a sign-in or sign-out made here.
export function CloudSettings({ cloud: { status, problem: loadProblem, setStatus } }: { cloud: Cloud }) {
  const [actProblem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const problem = actProblem || loadProblem;
  const pending = status?.signIn?.state === "pending";

  const act = async (call: () => Promise<CloudStatus>, then?: (s: CloudStatus) => void) => {
    setProblem("");
    setBusy(true);
    try {
      const s = await call();
      setStatus(s);
      then?.(s);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  const signIn = () =>
    act(signInToCloud, (s) => {
      if (s.signIn?.verificationUri) window.open(s.signIn.verificationUri, "_blank", "noopener");
    });

  const ended = status?.signIn && status.signIn.state !== "pending" ? status.signIn.error || `The sign-in ${status.signIn.state}.` : "";
  return (
    <section aria-labelledby="settings-cloud" className="cloud-settings">
      <h3 id="settings-cloud">Code Factory Cloud</h3>
      {!status?.signedIn && <Offers />}
      {!status ? (
        problem ? <p role="alert">{problem}</p> : <p>Loading…</p>
      ) : status.signedIn ? (
        <>
          <AccountRows status={status} busy={busy} onSignOut={() => act(signOutOfCloud)} />
          {status.error && <p role="alert">Code Factory Cloud didn't answer: {status.error}</p>}
          {problem && <p role="alert">{problem}</p>}
        </>
      ) : (
        <>
          {pending && status.signIn && (
            <div role="status" className="cloud-sign-in">
              <p>
                Enter the code <b>{status.signIn.userCode}</b> at{" "}
                <a href={status.signIn.verificationUri} target="_blank" rel="noopener noreferrer">
                  {status.signIn.verificationUri}
                </a>
              </p>
              <p className="muted">Waiting for GitHub…</p>
            </div>
          )}
          {ended && <p role="alert">{ended}</p>}
          {problem && <p role="alert">{problem}</p>}
          {status.macName && <p>Your account will list this Mac as {status.macName}.</p>}
          {!pending && (
            <Actions>
              <button type="button" disabled={busy} onClick={signIn}>
                Sign in
              </button>
            </Actions>
          )}
        </>
      )}
      <StatusPageLink />
    </section>
  );
}

// Offers is what Code Factory Cloud offers and that it is paid, for someone deciding whether to sign in.
function Offers() {
  return (
    <>
      <p>Code Factory is free and needs no account.</p>
      <ul className="cloud-offers">
        <li aria-label="Relay">
          <b>Relay</b> <Cost>Paid · subscription</Cost>
          <p>Open the console from anywhere, with nothing to set up on your router.</p>
        </li>
        <li aria-label="Cloud workers">
          <b>Cloud workers</b> <Cost>Paid · subscription plus usage</Cost>
          <p>Workers that Code Factory Cloud runs for you.</p>
        </li>
      </ul>
    </>
  );
}

// AccountRows is the signed-in account, a row each: its GitHub login with the account page and Sign out, then what it
// includes, with the guide to setting up a cloud worker when it includes them. With no account read, only the first: what
// it includes isn't known.
function AccountRows({ status, busy, onSignOut }: { status: CloudStatus; busy: boolean; onSignOut: () => void }) {
  const account = status.account;
  return (
    <ul className="cloud-rows">
      <li aria-label="Account">
        <div className="cloud-row">
          <b className="cloud-row-text">{account?.login ?? "(unknown)"}</b>
          <div className="cloud-row-buttons">
            <LinkButton href={status.accountPage}>Your account</LinkButton>
            <button type="button" disabled={busy} onClick={onSignOut}>
              Sign out
            </button>
          </div>
        </div>
      </li>
      {account && (
        <>
          <li aria-label="Relay">
            <div className="cloud-row">
              <b>Relay</b>
              <span>{account.relay ? account.relayHostname || "Included" : "Not included"}</span>
            </div>
          </li>
          <li aria-label="Cloud workers">
            <div className="cloud-row">
              <b>Cloud workers</b>
              <span>{account.workers ? `Up to ${account.workerLimit ?? 0} at once` : "Not included"}</span>
            </div>
            {account.workers && (
              <>
                <CloudSpend account={account} />
                {account.app && <GitHubAppState app={account.app} />}
                <p>
                  <a href={CLOUD_WORKER_SETUP_DOCS} target="_blank" rel="noopener noreferrer">
                    How to set up a cloud worker
                  </a>
                </p>
              </>
            )}
          </li>
        </>
      )}
    </ul>
  );
}

// LinkButton is a link to another site, in a new tab, that looks like the console's buttons.
function LinkButton({ href, children }: { href: string; children: string }) {
  return (
    <a className="button" href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  );
}

// RemoteCloudSettings is the Cloud tab on a remote device, there while the Mac holds a token: a link to the account page,
// where to sign out, and a link to the status page. The server tells a remote device nothing else of the account. It
// doesn't say that the Mac is signed in: a token revoked on the account page stays until Code Factory Cloud next refuses it.
export function RemoteCloudSettings({ accountPage }: { accountPage: string }) {
  return (
    <section aria-labelledby="settings-cloud" className="cloud-settings">
      <h3 id="settings-cloud">Code Factory Cloud</h3>
      <div className="cloud-row">
        <LinkButton href={accountPage}>Your account</LinkButton>
        <span className="muted">Sign out on your Mac</span>
      </div>
      <StatusPageLink />
    </section>
  );
}

// StatusPageLink is the Cloud tab's last line: where to see whether Code Factory Cloud is down. Only a link: nothing asks
// the status page for anything until it is clicked.
function StatusPageLink() {
  return (
    <p className="cloud-status">
      <a href={STATUS_PAGE} target="_blank" rel="noopener noreferrer">
        Service status
      </a>
    </p>
  );
}

// CloudSpend is cloud workers' usage this month against the spend cap, and, once it is reached, that no new job
// starts on them. The cap is changed on the account page.
function CloudSpend({ account }: { account: CloudAccount }) {
  const used = account.usageCents ?? 0;
  return (
    <>
      <p>{account.spendCapCents ? `${dollars(used)} of ${dollars(account.spendCapCents)} spend cap this month` : thisMonth(used)}</p>
      {account.spendCapReached && (
        <p role="alert">
          Your spend cap is reached: jobs running on cloud workers finish, and no new one starts on them until you raise
          it on your account page.
        </p>
      )}
    </>
  );
}

// GitHubAppState is the repos the Code Factory GitHub App is installed on: cloud workers' jobs reach GitHub only through
// it, so only those repos' jobs run there. Select repos installs it, or changes its repos, on GitHub.
function GitHubAppState({ app }: { app: CloudApp }) {
  const repos = app.installed ? (app.repos ?? []) : [];
  return (
    <div className="cloud-row">
      <span className="cloud-row-text">
        {repos.length > 0 ? `Runs jobs for ${repos.join(", ")}` : "No repos yet: jobs can't run here"}
      </span>
      {app.installUrl && <LinkButton href={app.installUrl}>Select repos</LinkButton>}
    </div>
  );
}
