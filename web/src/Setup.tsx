import { type FormEvent, useEffect, useState } from "react";
import { AddedSignIn, addedAccount, emptyNewAccount, type NewAccount, NewAccountFields } from "./Accounts";
import { Actions } from "./Field";
import { type Account, type ClaudeFolder, type ConfigStatus, getSetupClaudeFolders, getSetupDefaultAccount, getSetupMachine, type MacSuggestion, type RepoAdd, type Setup } from "./api";
import { DEFAULT_IMPLEMENTERS, NumberFields } from "./MachineNumbers";
import { errorMessage, PendingButton, usePendingSubmit } from "./Pending";
import { RepoFields } from "./Repos";
import { SignIn } from "./SignIn";

type NamedAccount = Setup["accounts"][number];

const ACCOUNT_NAME = /^[A-Za-z0-9_-]{1,40}$/;

// isDefaultFolder says whether dir is the default account's config folder spelled from ~ (~/.claude, ~/.claude/,
// ~/./.claude). The page doesn't know the home folder, so the server catches the absolute spellings at Finish.
function isDefaultFolder(dir: string): boolean {
  const parts = dir.split("/").filter((p) => p !== "" && p !== ".");
  return parts.length === 2 && parts[0] === "~" && parts[1] === ".claude";
}

// accountProblem is why the config's checks would refuse an account the wizard adds, if they would: the name's
// pattern, a config folder, default reserved, the default account's folder, a name already added, or a folder another
// account added has. The server checks again at Finish.
function accountProblem(a: NamedAccount, added: NamedAccount[]): string | null {
  if (a.name === "default") return '"default" names the default account (CLAUDE_CONFIG_DIR unset): give this one another name';
  if (!ACCOUNT_NAME.test(a.name) || a.configDir === "") return "an account needs a name (letters, digits, - and _) and a config folder";
  if (isDefaultFolder(a.configDir))
    return `${a.configDir} is the default account's folder: claude takes it as another login when CLAUDE_CONFIG_DIR names it, so run the repo on the default account instead of adding a named account for it`;
  if (added.some((b) => b.name === a.name)) return `there is already an account named ${a.name}`;
  const other = added.find((b) => sameFolder(b.configDir, a.configDir));
  if (other)
    return `accounts ${other.name} and ${a.name} share the config folder ${a.configDir}: one folder holds one login, so give each account a folder of its own`;
  return null;
}

// SetupWizard is the setup wizard, shown while code-factory has no config file, or after the setup screen's confirmed
// Start fresh (startFresh), when Finish replaces the config file that failed to load. Step 1 shows the Claude login it
// found (the default account, checked once as the wizard opens) and can add named accounts for other logins: the
// Claude config folders it found in the home folder, offered with a suggested name, or any folder typed in; most
// setups add none. Step 2 is the first repo, with Add repo's fields, offered the default
// account and the ones just added, and the Mac's own sessions and implementers at once, filled in with what its CPUs and
// memory suggest, or with the defaults when they can't be read. Its steps stay in the page until Finish setup, which saves
// the accounts, the repo and the numbers in one request; nothing is written before it. onFinish resolves once the config is written, or throws the
// server's reason, which the wizard shows in place. Inside Code Factory.app (inApp) the first step says the app lives in
// the menu bar, and the last step has Open Code Factory at login, checked to start with, sent with Finish setup;
// elsewhere neither is shown, and nothing about Open at login is sent.
export function SetupWizard({
  startFresh,
  inApp,
  onFinish,
}: {
  startFresh?: boolean;
  inApp?: boolean;
  onFinish: (setup: Setup) => Promise<void>;
}) {
  const [openAtLogin, setOpenAtLogin] = useState(true);
  const [step, setStep] = useState<"accounts" | "repo">("accounts");
  const [accounts, setAccounts] = useState<NamedAccount[]>([]);
  const [repo, setRepo] = useState<RepoAdd>({ folder: "", sessionsAtOnce: 1, issuesPerGroup: 5, account: "", onlyAssignedToMe: false });
  const [found, setFound] = useState<Found>({ kind: "checking" });
  const [folders, setFolders] = useState<ClaudeFolder[]>([]);
  const [suggestion, setSuggestion] = useState<MacSuggestion>(); // undefined: not answered yet
  const [typed, setTyped] = useState<Partial<MacNumbers>>({}); // what was changed of the Mac's numbers
  const suggested = suggestion?.suggested;
  const numbers: MacNumbers = {
    sessions: suggested ? String(suggested.sessions) : "",
    implementers: String(suggested?.implementers ?? DEFAULT_IMPLEMENTERS),
    ...typed,
  };
  const setup = { accounts, repo, sessionsAtOnce: Number(numbers.sessions), implementersAtOnce: Number(numbers.implementers) };
  // recheck asks the server for the default account again: after its Sign in, to say it found it.
  const recheck = async () => {
    try {
      setFound({ kind: "ok", account: await getSetupDefaultAccount() });
    } catch (err: unknown) {
      setFound({ kind: "failed", error: errorMessage(err) });
    }
  };
  useEffect(() => {
    let live = true;
    getSetupDefaultAccount().then(
      (account) => live && setFound({ kind: "ok", account }),
      (err: unknown) => live && setFound({ kind: "failed", error: err instanceof Error ? err.message : String(err) }),
    );
    // Folders it couldn't look for are left out: the step is then as it is with none found.
    getSetupClaudeFolders().then(
      (f) => live && setFolders(f),
      () => {},
    );
    getSetupMachine().then(
      (s) => live && setSuggestion(s),
      () => live && setSuggestion({}), // the defaults
    );
    return () => {
      live = false;
    };
  }, []);
  return (
    <section className="setup" aria-labelledby="setup">
      <h2 id="setup">Set up Code Factory</h2>
      <p>
        {startFresh ? "Finishing replaces the config file that failed to load." : "Code Factory has no config file yet."} Nothing is
        saved until Finish setup.
      </p>
      {step === "accounts" ? (
        <>
          {inApp && <MenuBarNote />}
          <AccountsStep
            found={found}
            onDefaultSignedIn={recheck}
            folders={folders}
            accounts={accounts}
            onChange={setAccounts}
            onNext={() => {
              // An account taken out since the repo chose it leaves the repo on the default account.
              if (!accounts.some((a) => a.name === repo.account)) setRepo({ ...repo, account: "" });
              setStep("repo");
            }}
          />
        </>
      ) : (
        <RepoStep
          accounts={accounts}
          repo={repo}
          onChange={setRepo}
          numbers={numbers}
          suggestion={suggestion}
          onNumbers={(n) => setTyped({ ...typed, ...n })}
          openAtLogin={inApp ? openAtLogin : undefined}
          onOpenAtLogin={setOpenAtLogin}
          onBack={() => setStep("accounts")}
          onFinish={() => onFinish(inApp ? { ...setup, openAtLogin } : setup)}
        />
      )}
    </section>
  );
}

// MacNumbers are the Mac's sessions and implementers at once as typed: empty sessions are no cap, and empty implementers
// the default, both sent as 0.
interface MacNumbers {
  sessions: string;
  implementers: string;
}

// MenuBarNote tells someone who just opened Code Factory.app where it went: the app has no window or Dock icon, only
// its menu bar icon, whose Open console brings this page back.
function MenuBarNote() {
  return (
    <aside className="setup-note" role="note" aria-label="Code Factory is in the menu bar">
      <strong>Code Factory is in the menu bar</strong>, at the top right of the screen, with no Dock icon or window. To come
      back to this console any time, click its icon and choose <strong>Open console</strong>.
    </aside>
  );
}

// Found is what the wizard's check of the default account found: still checking, its status, or why the check failed.
type Found = { kind: "checking" } | { kind: "ok"; account: Account } | { kind: "failed"; error: string };

// DefaultLogin says what the wizard found of claude's own login, the account jobs run on unless a repo names another;
// not signed in, it offers Sign in for it (CLAUDE_CONFIG_DIR unset), and onSignedIn checks it again.
function DefaultLogin({ found, onSignedIn }: { found: Found; onSignedIn: () => Promise<void> }) {
  if (found.kind === "checking") return <p role="status">Looking for your Claude login…</p>;
  const a = found.kind === "ok" ? found.account : null;
  if (a && a.checked && !a.error && a.loggedIn) {
    return (
      <p role="status">
        Found your Claude login (~/.claude){a.plan ? `, on the ${a.plan} plan` : ""}. Jobs run on it: there is nothing you
        need to add here.
      </p>
    );
  }
  if (a && a.checked && !a.error) {
    return (
      <div className="setup-default-login">
        <p role="status">Your Claude login (~/.claude) isn't signed in. Jobs run on it, so sign it in, now or after setup.</p>
        <SignIn configDir="" onSignedIn={onSignedIn} />
      </div>
    );
  }
  const why = found.kind === "failed" ? found.error : a?.error;
  return (
    <p role="status">
      Code Factory couldn't check your Claude login{why ? `: ${why}` : ""}.
      Jobs run on claude's own login (~/.claude) all the same.
    </p>
  );
}

// sameFolder is whether two config folders, as typed, are one folder: ignoring spaces around them, trailing slashes
// and case, so ~/.Claude-Work/ is ~/.claude-work (as on macOS's disk, and as the server's check has it). The page
// doesn't know the home folder, so an absolute path to a folder in it still counts as another folder.
function sameFolder(a: string, b: string): boolean {
  const norm = (d: string) => d.trim().replace(/(.)\/+$/, "$1").toLowerCase();
  return norm(a) === norm(b);
}

// FoundFolders offers the Claude config folders the wizard found (those not added yet), each as an account to add
// with one click, under the name made from its folder's name or one the user types. A suggested name already taken
// starts empty. Each runs through accountProblem as a typed account does.
function FoundFolders({ folders, accounts, onChange }: { folders: ClaudeFolder[]; accounts: NamedAccount[]; onChange: (a: NamedAccount[]) => void }) {
  const [names, setNames] = useState<Record<string, string>>({});
  const [problems, setProblems] = useState<Record<string, string>>({});
  const offered = folders.filter((f) => !accounts.some((a) => sameFolder(a.configDir, f.configDir)));
  if (offered.length === 0) return null;
  const nameOf = (f: ClaudeFolder) => names[f.configDir] ?? (accounts.some((a) => a.name === f.suggestedName) ? "" : f.suggestedName);
  const add = (e: FormEvent, f: ClaudeFolder) => {
    e.preventDefault();
    const a = { name: nameOf(f).trim(), configDir: f.configDir };
    const refused = accountProblem(a, accounts);
    setProblems({ ...problems, [f.configDir]: refused ?? "" });
    if (!refused) onChange([...accounts, a]);
  };
  return (
    <div>
      <p>Found on the Mac: Claude config folders signed in through CLAUDE_CONFIG_DIR. Add the ones jobs should run on.</p>
      <div className="fields">
        {offered.map((f) => (
          <form key={f.configDir} onSubmit={(e) => add(e, f)}>
            {/* a Field row: the folder in the label column, its account name and Add in the control column */}
            <fieldset className="field found-folder" aria-label={`Found ${f.configDir}`}>
              <code>{f.configDir}</code>
              <div className="control">
                <input
                  type="text"
                  aria-label={`Name for ${f.configDir}`}
                  placeholder="account name"
                  value={nameOf(f)}
                  onChange={(e) => setNames({ ...names, [f.configDir]: e.target.value })}
                />
                <button type="submit" aria-label={`Add ${f.configDir}`}>
                  Add
                </button>
              </div>
              {problems[f.configDir] && <p role="alert">{problems[f.configDir]}</p>}
            </fieldset>
          </form>
        ))}
      </div>
    </div>
  );
}

function AccountsStep({
  found,
  onDefaultSignedIn,
  folders,
  accounts,
  onChange,
  onNext,
}: {
  found: Found;
  onDefaultSignedIn: () => Promise<void>;
  folders: ClaudeFolder[];
  accounts: NamedAccount[];
  onChange: (a: NamedAccount[]) => void;
  onNext: () => void;
}) {
  const [form, setForm] = useState<NewAccount | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  // added are the accounts Add account added, by name: each checks its folder and signs in, at once for a new
  // folder (true). Those added from a found folder have plain Sign in.
  const [added, setAdded] = useState<Record<string, boolean>>({});
  const add = (e: FormEvent) => {
    e.preventDefault();
    if (form === null) return;
    const a = addedAccount(form);
    const refused = accountProblem(a, accounts);
    if (refused) {
      setProblem(refused);
      return;
    }
    setProblem(null);
    onChange([...accounts, a]);
    setAdded({ ...added, [a.name]: !form.existing });
    setForm(null);
  };
  return (
    <div>
      <h3>Claude account</h3>
      <DefaultLogin found={found} onSignedIn={onDefaultSignedIn} />
      <p>
        Only if some repos should run on a different Claude login (signed in with its own config folder, through
        CLAUDE_CONFIG_DIR), add it as a named account. Most setups add none.
      </p>
      {accounts.length > 0 && (
        <ul className="setup-accounts">
          {accounts.map((a) => (
            <li key={a.name} aria-label={a.name}>
              <strong>{a.name}</strong> ({a.configDir}){" "}
              <button
                type="button"
                aria-label={`Remove ${a.name}`}
                onClick={() => {
                  onChange(accounts.filter((b) => b !== a));
                  const { [a.name]: _, ...rest } = added;
                  setAdded(rest);
                }}
              >
                Remove
              </button>
              {a.name in added ? <AddedSignIn configDir={a.configDir} autoStart={added[a.name]} /> : <SignIn configDir={a.configDir} />}
            </li>
          ))}
        </ul>
      )}
      <FoundFolders folders={folders} accounts={accounts} onChange={onChange} />
      {form === null ? (
        <p>
          <button type="button" onClick={() => setForm(emptyNewAccount)}>
            Add another account
          </button>
        </p>
      ) : (
        <form aria-label="Add account" onSubmit={add}>
          <NewAccountFields form={form} onChange={setForm} onProblem={setProblem} />
          <p>Add signs it in at once, unless it's signed in already.</p>
          {problem && <p role="alert">{problem}</p>}
          <Actions>
            <button type="submit">Add</button>
            <button
              type="button"
              onClick={() => {
                setForm(null);
                setProblem(null);
              }}
            >
              Cancel
            </button>
          </Actions>
        </form>
      )}
      <div className="step-nav">
        <button type="button" onClick={onNext}>
          Next
        </button>
      </div>
    </div>
  );
}

function RepoStep({
  accounts,
  repo,
  onChange,
  numbers,
  suggestion,
  onNumbers,
  openAtLogin,
  onOpenAtLogin,
  onBack,
  onFinish,
}: {
  accounts: NamedAccount[];
  repo: RepoAdd;
  onChange: (r: RepoAdd) => void;
  numbers: MacNumbers;
  suggestion?: MacSuggestion; // what the numbers are filled in with; undefined: not known yet, and Finish setup waits
  onNumbers: (n: Partial<MacNumbers>) => void;
  openAtLogin?: boolean; // the Open at login box; undefined: not offered
  onOpenAtLogin: (on: boolean) => void;
  onBack: () => void;
  onFinish: () => Promise<void>;
}) {
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, onSubmit] = usePendingSubmit(onFinish, setProblem);
  // The account choice: the default account, then the ones just added (not checked yet: nothing runs before Finish).
  const unchecked = (name: string, configDir?: string): Account => ({ name, configDir, checked: false, loggedIn: false, usage: [], noCap: true, usageCap: 70, loadHomeClaudeMd: false, loadHomeClaudeMdOnWorkers: false });
  const choices: Account[] = [unchecked(""), ...accounts.map((a) => unchecked(a.name, a.configDir))];
  return (
    <form aria-labelledby="setup-repo" onSubmit={onSubmit}>
      <h3 id="setup-repo">First repo</h3>
      <p>Its checkout folder: the repo's owner/name comes from its GitHub remote. It starts with Auto off and Merge set to Ask.</p>
      <RepoFields accounts={choices} value={repo} onChange={onChange} onProblem={setProblem} />
      <fieldset className="choices">
        <legend>This Mac</legend>
        <p>
          How much runs on this Mac at once, across every repo.{" "}
          {!suggestion
            ? "Reading its CPUs and memory…"
            : suggestion.suggestedFrom
              ? `Suggested from its ${suggestion.suggestedFrom}, half of the memory left for your apps.`
              : "Its CPUs and memory couldn't be read, so these are the defaults."}{" "}
          Leave sessions empty for no cap. Change them, or test the Mac, later in Settings › Workers.
        </p>
        <div className="machine-numbers">
          <NumberFields
            machine="the Mac"
            noCap
            sessions={numbers.sessions}
            implementers={numbers.implementers}
            onSessions={(sessions) => onNumbers({ sessions })}
            onImplementers={(implementers) => onNumbers({ implementers })}
          />
        </div>
      </fieldset>
      {openAtLogin !== undefined && (
        <p>
          <label>
            <input type="checkbox" checked={openAtLogin} onChange={(e) => onOpenAtLogin(e.target.checked)} /> Open Code Factory at login
          </label>{" "}
          It then starts by itself after a restart. Change it later from the menu bar or in System Settings.
        </p>
      )}
      {problem && <p role="alert">{problem}</p>}
      <div className="step-nav">
        <button type="button" onClick={onBack}>
          Back
        </button>
        <PendingButton type="submit" pending={busy} busyLabel="Finishing setup…" disabled={!suggestion}>
          Finish setup
        </PendingButton>
      </div>
    </form>
  );
}

// ConfigProblem is the setup screen, shown while the config file fails to load: its path and the error, and two ways
// on. Reload reads the file again after a hand fix (onReload resolves once the page has the new status, or throws).
// Start fresh, once confirmed, opens the setup wizard, whose Finish replaces the file. The file is never touched here.
export function ConfigProblem({ status, onReload, onStartFresh }: { status: ConfigStatus; onReload: () => Promise<void>; onStartFresh: () => void }) {
  const [confirming, setConfirming] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const reload = async () => {
    setProblem(null);
    try {
      await onReload();
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  return (
    <section className="setup" aria-labelledby="config-problem">
      <h2 id="config-problem">The config file failed to load</h2>
      <p>
        Code Factory runs nothing until a config loads. It never changes the file on its own: fix it by hand and
        reload, or start fresh.
      </p>
      <dl>
        <dt>File</dt>
        <dd>
          <code>{status.path}</code>
        </dd>
        <dt>Error</dt>
        <dd>
          <pre>{status.error}</pre>
        </dd>
      </dl>
      {problem && <p role="alert">{problem}</p>}
      {confirming ? (
        <p>
          Start fresh with the setup wizard? Finishing it replaces this file, and what it holds now is lost.{" "}
          <button type="button" onClick={onStartFresh}>
            Replace the config file
          </button>{" "}
          <button type="button" onClick={() => setConfirming(false)}>
            Cancel
          </button>
        </p>
      ) : (
        <p>
          <PendingButton busyLabel="Reloading…" onClick={reload}>
            Reload
          </PendingButton>{" "}
          <button type="button" onClick={() => setConfirming(true)}>
            Start fresh
          </button>
        </p>
      )}
    </section>
  );
}
