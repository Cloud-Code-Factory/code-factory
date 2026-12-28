import { Fragment, useContext, useEffect, useId, useRef, useState } from "react";
import { FolderField, NamesFolders } from "./FolderField";
import { type Account, type AccountEdit, checkLogin, type UsageWindow } from "./api";
import { Actions, Field } from "./Field";
import { AboutAddingAccounts, FoundFolders, useFolderLook } from "./FoundFolders";
import { errorMessage, PendingButton, usePending, usePendingSubmit } from "./Pending";
import { SignIn } from "./SignIn";

const WINDOW_NAMES: Record<string, string> = { five_hour: "5-hour", seven_day: "weekly" };

// accountLabel names an account: "" is the default account (claude's own login, CLAUDE_CONFIG_DIR unset).
export function accountLabel(name: string): string {
  return name === "" ? "default account" : name;
}

// AccountsPanel is Settings' Accounts: each account's plan, when its login ends, its usage from the status line (or
// that no usage figures came and nothing caps Auto), and its usage cap. Auto pauses at the account's cap (70% unless
// set) of either window and when a login ends; there is no fallback to another account. Every account's usage cap
// can be set, and named accounts can be added, edited and removed (each call resolves once saved, or throws the
// server's reason, shown in place), and a capped account says so in a paragraph. An account offered Sign in (its login
// ended, it isn't signed in, or it isn't signed in with claude.ai) has Sign in beside that notice; onSignedIn reads the
// accounts again once it signs in.
export function AccountsPanel({
  accounts,
  edit,
  onSignedIn,
}: {
  accounts: Account[];
  edit: AccountEditing;
  onSignedIn?: () => Promise<void> | void;
}) {
  const id = useId();
  if (accounts.length === 0) return null;
  return (
    <section aria-labelledby={id}>
      <h2 id={id}>Accounts</h2>
      <ul>
        {accounts.map((a) => {
          const label = accountLabel(a.name);
          return (
            <li key={a.name} aria-label={label}>
              <strong>{label}</strong>
              {a.configDir && <span> ({a.configDir})</span>}
              {!a.checked ? (
                <span> checking…</span>
              ) : a.error ? (
                <span> {a.error}</span>
              ) : (
                <>
                  {a.plan && <span> · {a.plan}</span>}
                  {a.loginEndsAt && <span> · login ends {a.loginEndsAt.slice(0, 10)}</span>}
                </>
              )}
              <span>
                {" · "}
                {a.noCap
                  ? "no cap: the status line gave no usage figures"
                  : a.usage.map((w, i) => (
                      <Fragment key={w.window}>
                        {i > 0 && ", "}
                        {usage(w)}
                      </Fragment>
                    ))}
              </span>
              <UsageCap account={a} onEdit={edit.onEdit} />
              {a.capped && <p role="status">Auto pauses at the usage cap: {a.capped}</p>}
              {a.setup && <p role="status">{a.setup}</p>}
              {a.signIn && (
                <>
                  <p role="status">{a.signIn}</p>
                  <SignIn configDir={a.configDir ?? ""} onSignedIn={onSignedIn} />
                </>
              )}
              {a.name !== "" && <HomeClaudeMd account={a} onEdit={edit.onEdit} />}
              {a.name !== "" && <AccountControls account={a} onEdit={edit.onEdit} onRemove={edit.onRemove} />}
            </li>
          );
        })}
      </ul>
      <AddAccount names={accounts.map((a) => a.name)} onAdd={edit.onAdd} onSignedIn={onSignedIn} />
    </section>
  );
}

// AccountEditing are the calls that add, edit and remove named accounts, and set any account's usage cap.
export interface AccountEditing {
  onAdd: (name: string, configDir: string) => Promise<void>;
  onEdit: (name: string, edit: AccountEdit) => Promise<void>;
  onRemove: (name: string) => Promise<void>;
}

// AccountFields are an account's name and config folder, as the add and edit forms (and the setup wizard) take them.
// The config folder can be chosen in the folder picker; its failure goes to onProblem, the form's alert.
export function AccountFields({
  name,
  configDir,
  onChange,
  onProblem,
}: {
  name: string;
  configDir: string;
  onChange: (name: string, configDir: string) => void;
  onProblem: (problem: string | null) => void;
}) {
  // The picker answers later: its folder goes in beside the name as it is then, not as it was when it opened.
  const latestName = useRef(name);
  latestName.current = name;
  return (
    <div className="fields">
      <Field label="Name">{(id) => <input id={id} type="text" required value={name} onChange={(e) => onChange(e.target.value, configDir)} />}</Field>
      <FolderField
        label="Config folder"
        kind="config"
        placeholder="~/.claude-work"
        value={configDir}
        onChange={(folder) => onChange(latestName.current, folder)}
        onProblem={onProblem}
      />
    </div>
  );
}

// newAccountFolder is the config folder Add account gives a new account: ~/.claude-<name>, with the name as typed.
// It is the one place the console makes it; the server expands the ~.
export function newAccountFolder(name: string): string {
  return `~/.claude-${name}`;
}

// NewAccount is Add account's form: the name, and, when existing is on ("Use a folder that's already signed in"), the
// config folder typed or picked. Off, the folder is newAccountFolder(name).
export interface NewAccount {
  name: string;
  configDir: string;
  existing: boolean;
}

export const emptyNewAccount: NewAccount = { name: "", configDir: "", existing: false };

// addedAccount is the account Add account adds from its form: the name, and the folder typed, or ~/.claude-<name>.
export function addedAccount(form: NewAccount): { name: string; configDir: string } {
  const name = form.name.trim();
  return { name, configDir: form.existing ? form.configDir.trim() : newAccountFolder(name) };
}

// NewAccountFields are Add account's fields, in Settings and in the setup wizard: a name, with its config
// folder (~/.claude-<name>) shown, not asked for. "Use a folder that's already signed in" shows the Config folder field
// and its picker instead, for a folder already set up through CLAUDE_CONFIG_DIR.
export function NewAccountFields({
  form,
  onChange,
  onProblem,
}: {
  form: NewAccount;
  onChange: (form: NewAccount) => void;
  onProblem: (problem: string | null) => void;
}) {
  return (
    <>
      {form.existing ? (
        <AccountFields
          name={form.name}
          configDir={form.configDir}
          onChange={(name, configDir) => onChange({ ...form, name, configDir })}
          onProblem={onProblem}
        />
      ) : (
        <div className="fields">
          <Field label="Name">
            {(id) => <input id={id} type="text" required value={form.name} onChange={(e) => onChange({ ...form, name: e.target.value })} />}
          </Field>
        </div>
      )}
      {!form.existing && (
        <p>
          Its config folder: <code>{newAccountFolder(form.name.trim() || "<name>")}</code>, made when it signs in.
        </p>
      )}
      <p>
        <label>
          <input type="checkbox" checked={form.existing} onChange={(e) => onChange({ ...form, existing: e.target.checked })} /> Use a folder
          that's already signed in
        </label>
      </p>
    </>
  );
}

// AddedSignIn is a just-added account's sign-in: it asks the server whether claude is signed in to the account's folder
// already. If it is, the account is signed in and nothing runs; otherwise it shows Sign in, started at once with
// autoStart (a new account's folder). It says to sign in as that account, name. A sign-in canceled or failed leaves the
// account as it is, with Sign in again.
export function AddedSignIn({ name, configDir, autoStart, onSignedIn }: { name: string; configDir: string; autoStart?: boolean; onSignedIn?: () => Promise<void> | void }) {
  const [signedIn, setSignedIn] = useState<boolean | null>(null);
  const done = useRef(onSignedIn);
  done.current = onSignedIn;
  useEffect(() => {
    let live = true;
    checkLogin(configDir).then(
      (yes) => {
        if (!live) return;
        setSignedIn(yes);
        if (yes) void done.current?.();
      },
      // A check that fails is no reason to hold up the sign-in: it runs as for a folder not signed in.
      () => live && setSignedIn(false),
    );
    return () => {
      live = false;
    };
  }, [configDir]);
  if (signedIn === null) return <p role="status">Checking whether it's signed in…</p>;
  if (signedIn) return <p role="status">It's already signed in: claude has a login in that folder.</p>;
  return <SignIn configDir={configDir} adding={name} autoStart={autoStart} onSignedIn={onSignedIn} />;
}

// AddAccount is Add account's form: a name, then Add saves the account and signs it in at once, in its new folder
// ~/.claude-<name>, unless claude is signed in there already. The Claude config folders found on the Mac are offered
// above it, and "Use a folder that's already signed in" takes any other; both offer Sign in for the folder should it need
// one. No step asks the user to type a command; Done closes it. A sign-in that doesn't finish leaves the account saved,
// with Sign in on its row. names are the accounts' names. A remote device isn't offered any of it (ADR 0009): a line
// says to add the account on the Mac instead.
function AddAccount({
  names,
  onAdd,
  onSignedIn,
}: {
  names: string[];
  onAdd: (name: string, configDir: string) => Promise<void>;
  onSignedIn?: () => Promise<void> | void;
}) {
  const namesFolders = useContext(NamesFolders);
  const [open, setOpen] = useState(false);
  const [added, setAdded] = useState<{ name: string; configDir: string; fresh: boolean } | null>(null);
  if (added !== null) {
    return (
      <div role="group" aria-label={`Sign in ${added.name}`}>
        <p>
          Added {added.name}, with its config folder <code>{added.configDir}</code>.
        </p>
        <AddedSignIn name={added.name} configDir={added.configDir} autoStart={added.fresh} onSignedIn={onSignedIn} />
        <Actions>
          <button type="button" onClick={() => setAdded(null)}>
            Done
          </button>
        </Actions>
      </div>
    );
  }
  if (!namesFolders) return <p>Add an account on the Mac, the computer that runs Code Factory.</p>;
  if (!open) {
    return (
      <p>
        <button type="button" onClick={() => setOpen(true)}>
          Add account
        </button>
      </p>
    );
  }
  const add = async (name: string, configDir: string, fresh: boolean) => {
    await onAdd(name, configDir);
    setOpen(false);
    setAdded({ name, configDir, fresh });
  };
  return <AddAccountForm names={names} onAdd={add} onCancel={() => setOpen(false)} />;
}

// AddAccountForm is Add account once opened, which is when it looks for folders. onAdd's fresh is false for a folder
// that was there before, found or given: its sign-in is offered, not started.
function AddAccountForm({
  names,
  onAdd,
  onCancel,
}: {
  names: string[];
  onAdd: (name: string, configDir: string, fresh: boolean) => Promise<void>;
  onCancel: () => void;
}) {
  const look = useFolderLook();
  const [form, setForm] = useState<NewAccount>(emptyNewAccount);
  const [problem, setProblem] = useState<string | null>(null);
  const [adding, onSubmit] = usePendingSubmit(() => {
    const a = addedAccount(form);
    return onAdd(a.name, a.configDir, !form.existing);
  }, setProblem);
  return (
    <>
      <AboutAddingAccounts />
      <FoundFolders look={look} names={names} onAdd={(name, configDir) => onAdd(name, configDir, false)} />
      <form aria-label="Add account" onSubmit={onSubmit}>
        <NewAccountFields form={form} onChange={setForm} onProblem={setProblem} />
        <p>Add signs it in at once, unless it's signed in already.</p>
        {problem && <p role="alert">{problem}</p>}
        <Actions>
          <PendingButton type="submit" pending={adding} busyLabel="Adding…">
            Add
          </PendingButton>
          <button type="button" onClick={onCancel}>
            Cancel
          </button>
        </Actions>
      </form>
    </>
  );
}

// AccountControls are a named account's Edit (its name and config folder) and Remove (after a confirmation). On a
// remote device the config folder is read-only and never sent (ADR 0009).
function AccountControls({
  account,
  onEdit,
  onRemove,
}: {
  account: Account;
  onEdit: (name: string, edit: AccountEdit) => Promise<void>;
  onRemove: (name: string) => Promise<void>;
}) {
  const [mode, setMode] = useState<"idle" | "edit" | "remove">("idle");
  const [form, setForm] = useState({ name: account.name, configDir: account.configDir ?? "" });
  const [problem, setProblem] = useState<string | null>(null);
  const names = useContext(NamesFolders);
  const done = () => {
    setMode("idle");
    setProblem(null);
  };
  const [saving, onSubmit] = usePendingSubmit(async () => {
    const edit: AccountEdit = {};
    if (form.name.trim() !== account.name) edit.newName = form.name.trim();
    if (names && form.configDir.trim() !== (account.configDir ?? "")) edit.configDir = form.configDir.trim();
    await onEdit(account.name, edit);
    done();
  }, setProblem);
  if (mode === "edit") {
    return (
      <form aria-label={`Edit ${account.name}`} onSubmit={onSubmit}>
        <AccountFields name={form.name} configDir={form.configDir} onChange={(name, configDir) => setForm({ name, configDir })} onProblem={setProblem} />
        {problem && <p role="alert">{problem}</p>}
        <Actions>
          <PendingButton type="submit" pending={saving} busyLabel="Saving…">
            Save
          </PendingButton>
          <button type="button" onClick={done}>
            Cancel
          </button>
        </Actions>
      </form>
    );
  }
  if (mode === "remove") {
    const remove = async () => {
      setProblem(null);
      try {
        await onRemove(account.name);
        done();
      } catch (err: unknown) {
        setProblem(errorMessage(err));
      }
    };
    return (
      <p className="danger-zone">
        Remove the {account.name} account from the config?{" "}
        <PendingButton className="danger" busyLabel="Removing…" onClick={remove}>
          Remove {account.name}
        </PendingButton>{" "}
        <button type="button" onClick={done}>
          Cancel
        </button>
        {problem && <span role="alert"> {problem}</span>}
      </p>
    );
  }
  return (
    <div className="account-actions">
      <button
        type="button"
        onClick={() => {
          setForm({ name: account.name, configDir: account.configDir ?? "" });
          setMode("edit");
        }}
      >
        Edit
      </button>
      <button type="button" className="danger" onClick={() => setMode("remove")}>
        Remove
      </button>
    </div>
  );
}

// UsageCap sets an account's usage cap, 1 to 100: the used percentage of either window at which Auto pauses its
// repos. It applies on the scheduler's next pass.
function UsageCap({ account, onEdit }: { account: Account; onEdit: (name: string, edit: AccountEdit) => Promise<void> }) {
  const [value, setValue] = useState(String(account.usageCap));
  const [saved, setSaved] = useState(account.usageCap);
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, onSubmit] = usePendingSubmit(() => onEdit(account.name, { usageCap: Number(value) }), setProblem);
  if (saved !== account.usageCap) {
    // The cap changed on the server (this form's save, or another page's): show it.
    setSaved(account.usageCap);
    setValue(String(account.usageCap));
  }
  return (
    <form aria-label={`Usage cap of ${accountLabel(account.name)}`} onSubmit={onSubmit}>
      <Field label="Usage cap">
        {(id) => (
          <>
            <input id={id} type="number" min={1} max={100} step={1} value={value} onChange={(e) => setValue(e.target.value)} />
            <span>%</span>
            <PendingButton type="submit" disabled={value === String(account.usageCap)} pending={saving} busyLabel="Saving…">
              Save cap
            </PendingButton>
          </>
        )}
      </Field>
      {problem && <p role="alert">{problem}</p>}
    </form>
  );
}

// HomeClaudeMd is a named account's two switches: with CLAUDE_CONFIG_DIR set, Claude Code skips
// ~/.claude/CLAUDE.md and ~/.claude/rules, so its jobs get their text added to the system prompt when the switch for
// where they run is on: this machine, or workers (each worker's own files). Each saves as it is clicked, for jobs
// started after it; a refusal shows in place.
function HomeClaudeMd({ account, onEdit }: { account: Account; onEdit: (name: string, edit: AccountEdit) => Promise<void> }) {
  const [saving, run] = usePending();
  const [problem, setProblem] = useState<string | null>(null);
  const toggle = (edit: AccountEdit) =>
    void run(async () => {
      setProblem(null);
      try {
        await onEdit(account.name, edit);
      } catch (err) {
        setProblem(errorMessage(err));
      }
    });
  return (
    <div role="group" aria-label={`CLAUDE.md of ${account.name}`} className="home-claude-md">
      <label>
        <input
          type="checkbox"
          checked={account.loadHomeClaudeMd}
          disabled={saving}
          onChange={(e) => toggle({ loadHomeClaudeMd: e.target.checked })}
        />{" "}
        Also load ~/.claude/CLAUDE.md on the Mac
      </label>
      <label>
        <input
          type="checkbox"
          checked={account.loadHomeClaudeMdOnWorkers}
          disabled={saving}
          onChange={(e) => toggle({ loadHomeClaudeMdOnWorkers: e.target.checked })}
        />{" "}
        … on workers (each worker's own)
      </label>
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}

function usage(w: UsageWindow): string {
  return `${WINDOW_NAMES[w.window] ?? w.window} ${Math.round(w.usedPercentage)}%`;
}

// AccountSelect picks one of the accounts by name ("" the default account).
export function AccountSelect({
  label,
  accounts,
  value,
  onChange,
  disabled = false,
}: {
  label: string;
  accounts: Account[];
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
}) {
  return (
    <label>
      {label} <AccountSelectInput accounts={accounts} value={value} onChange={onChange} disabled={disabled} />
    </label>
  );
}

// AccountSelectInput is AccountSelect's select alone, for a form's Field, which labels it by id.
export function AccountSelectInput({
  id,
  accounts,
  value,
  onChange,
  disabled = false,
}: {
  id?: string;
  accounts: Account[];
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
}) {
  return (
    <select id={id} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      {accounts.map((a) => (
        <option key={a.name} value={a.name}>
          {accountLabel(a.name)}
        </option>
      ))}
    </select>
  );
}
