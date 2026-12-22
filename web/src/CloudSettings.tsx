import { useCallback, useEffect, useState } from "react";
import { type CloudAccount, type CloudApp, type CloudStatus, getCloud, signInToCloud, signOutOfCloud } from "./api";
import { Actions } from "./Field";
import { errorMessage } from "./Pending";
import { dollars } from "./money";

const POLL_MS = 1000; // how often a sign-in under way is checked on
const REFRESH_MS = 30_000; // how often the account is read again while signed in

// CloudSettings is the Mac's Code Factory Cloud section in Settings: Sign in with GitHub's device flow (its
// code shown and its page opened, then checked on until it is done, denied or expired), with the name a sign-in sends
// for this Mac, and once signed in the GitHub login, whether the account includes the relay, a link to the account
// page, and Sign out. Settings shows it on the Mac's console only: a remote device can't link the Mac to an account,
// and its API refuses these calls. Settings keeps the status (status, set with onStatus), so Remote access follows a
// sign-in or sign-out made here.
export function CloudSettings({ status, onStatus: setStatus }: { status: CloudStatus | null; onStatus: (s: CloudStatus) => void }) {
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => setStatus(await getCloud()), [setStatus]);
  useEffect(() => {
    load().catch((err: unknown) => setProblem(errorMessage(err)));
  }, [load]);
  const pending = status?.signIn?.state === "pending";
  // Cloud workers' usage and the spend cap are read again while Settings is open.
  const signedIn = status?.signedIn ?? false;
  useEffect(() => {
    if (!signedIn) return;
    const t = setInterval(() => load().catch(() => {}), REFRESH_MS);
    return () => clearInterval(t);
  }, [signedIn, load]);
  useEffect(() => {
    if (!pending) return;
    const t = setInterval(() => load().catch(() => {}), POLL_MS);
    return () => clearInterval(t);
  }, [pending, load]);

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
      <p>
        An account with Code Factory Cloud, signed in with GitHub, gives this Mac the relay: remote access from anywhere
        without opening a port on your router, and cloud workers: workers Code Factory Cloud runs for you. Without one, Code Factory never contacts Code Factory Cloud.
      </p>
      {!status ? (
        problem ? <p role="alert">{problem}</p> : <p>Loading…</p>
      ) : status.signedIn ? (
        <>
          <p>
            Signed in as <b>{status.account?.login ?? "(unknown)"}</b> on GitHub.
          </p>
          {status.account && (
            <p>{status.account.relay ? `Includes the relay, at ${status.account.relayHostname ?? ""}.` : "Doesn't include the relay."}</p>
          )}
          {status.account && (
            <p>
              {status.account.workers
                ? `Includes cloud workers, up to ${status.account.workerLimit} at once: add them in Settings › Workers.`
                : "Doesn't include cloud workers."}
            </p>
          )}
          {status.account?.workers && <CloudSpend account={status.account} />}
          {status.account?.app && <GitHubAppState app={status.account.app} />}
          {status.error && <p role="alert">Code Factory Cloud didn't answer: {status.error}</p>}
          <p>
            <a href={status.accountPage} target="_blank" rel="noopener noreferrer">
              Your account
            </a>{" "}
            <span className="muted">to subscribe, change your plan or your spend cap, or cancel.</span>
          </p>
          {problem && <p role="alert">{problem}</p>}
          <Actions>
            <button type="button" disabled={busy} onClick={() => act(signOutOfCloud)}>
              Sign out
            </button>
          </Actions>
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
    </section>
  );
}

// CloudSpend is cloud workers' usage this month against the spend cap, and, once it is reached, that no new job
// starts on them. The cap is changed on the account page.
function CloudSpend({ account }: { account: CloudAccount }) {
  const used = dollars(account.usageCents ?? 0);
  return (
    <>
      <p>
        {account.spendCapCents
          ? `Cloud workers used ${used} of your ${dollars(account.spendCapCents)} spend cap this month.`
          : `Cloud workers used ${used} this month.`}
      </p>
      {account.spendCapReached && (
        <p role="alert">
          Your spend cap is reached: jobs running on cloud workers finish, and no new one starts on them until you raise
          it on your account page.
        </p>
      )}
    </>
  );
}

// GitHubAppState is the Code Factory GitHub App's state: cloud workers' jobs reach GitHub only through it, so a
// repo runs on them only where it is installed. Its link installs it, or changes its repos, on GitHub.
function GitHubAppState({ app }: { app: CloudApp }) {
  const repos = app.repos ?? [];
  const link = (name: string) =>
    app.installUrl ? (
      <>
        {" "}
        <a href={app.installUrl} target="_blank" rel="noopener noreferrer">
          {name}
        </a>
      </>
    ) : null;
  return app.installed && repos.length > 0 ? (
    <p>
      The Code Factory GitHub App is installed on {repos.join(", ")}: only those repos' jobs run on cloud workers.
      {link("Change its repos")}
    </p>
  ) : (
    <p>
      The Code Factory GitHub App isn't installed on any repo, so no job runs on cloud workers: it is how their jobs reach GitHub, as you.
      {link("Install the Code Factory GitHub App")}
    </p>
  );
}
