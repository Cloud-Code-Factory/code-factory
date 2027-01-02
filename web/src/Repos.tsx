import { useContext, useState } from "react";
import type { MachineKind } from "./machineKinds";
import { KindsList, macUncapped, offersWorkers } from "./WhereJobsRun";
import { AccountSelectInput } from "./Accounts";
import { Actions, CheckField, Field, GroupField } from "./Field";
import { GearIcon } from "./GearIcon";
import { Modal } from "./Modal";
import { NamesFolders } from "./FolderField";
import { RepoFolder } from "./RepoFolder";
import { RepoPlace } from "./RepoPlace";
import { TerminalAllowed } from "./Terminal";
import { ownInstalls, ToolInstalls } from "./ToolInstalls";
import { type Account, type Labels, type Model, type RepoAdd, type RepoEdit, type RepoState } from "./api";
import { errorMessage, PendingButton, usePendingSubmit } from "./Pending";

// toolNames are the command names typed in Commands its jobs need on a worker.
const toolNames = (text: string) => text.split(/[\s,]+/).filter((t) => t !== "");

// toolsHint is the hint of Commands its jobs need on a worker; have are the commands all the repo's workers have.
const toolsHint = (have: string[]) =>
  "What its jobs run beyond tmux, git, gh, node and claude, such as go and make: they go only to workers that have all of it. docker counts only while its daemon answers." +
  (have.length > 0 ? ` Your workers already have: ${have.join(", ")}.` : "");

const DEFAULT_LABELS: Labels = { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" };
// MODEL_NAMES are the models sessions can start on, as the console names them.
export const MODEL_NAMES: Record<Model, string> = { opus: "Opus", sonnet: "Sonnet" };
const EMPTY_ADD: RepoAdd = { name: "", sessionsAtOnce: 1, issuesPerGroup: 5, account: "", onlyAssignedToMe: false };

// ADD_REPO_ELSEWHERE is what a remote device without the live terminal shows in place of Add repo.
const ADD_REPO_ELSEWHERE =
  "Add a repo on the Mac, the computer that runs Code Factory, or allow the live terminal for other devices there to add one from here.";

// AddRepo is the Add repo button and the modal it opens: the repo's GitHub name or its folder (RepoPlace),
// sessions at once, issues per group, account and only assigned to me. A new repo starts with Auto off and Merge set to Ask.
// onAdd resolves when the repo was added, or throws the server's reason, which the modal shows. A remote device adds one
// by its name alone, and only where TerminalAllowed (ADR 0009): without it, ADD_REPO_ELSEWHERE shows instead.
export function AddRepo({ accounts, onAdd }: { accounts: Account[]; onAdd: (add: RepoAdd) => Promise<void> }) {
  const terminals = useContext(TerminalAllowed);
  const [open, setOpen] = useState(false);
  const [add, setAdd] = useState<RepoAdd>(EMPTY_ADD);
  const [problem, setProblem] = useState<string | null>(null);
  const close = () => {
    setOpen(false);
    setAdd(EMPTY_ADD);
    setProblem(null);
  };
  const [adding, onSubmit] = usePendingSubmit(async () => {
    await onAdd(add);
    close();
  }, setProblem);
  if (!terminals) return <p>{ADD_REPO_ELSEWHERE}</p>;
  return (
    <>
      <p>
        <button type="button" onClick={() => setOpen(true)}>
          Add repo
        </button>
      </p>
      <Modal open={open} onClose={close} title="Add repo">
        <form onSubmit={onSubmit}>
          <RepoFields accounts={accounts} value={add} onChange={setAdd} onProblem={setProblem} />
          {problem && <p role="alert">{problem}</p>}
          <Actions>
            <PendingButton type="submit" pending={adding} busyLabel="Adding…">
              Add
            </PendingButton>
            <button type="button" onClick={close}>
              Cancel
            </button>
          </Actions>
        </form>
      </Modal>
    </>
  );
}

// RepoFields are a new repo's fields, as Add repo and the setup wizard ask for them: its GitHub name or its folder
// (RepoPlace), sessions at once, issues per group, account (only when there is more
// than the default one) and only assigned to me. A folder picker's failure goes to onProblem.
export function RepoFields({
  accounts,
  value,
  onChange,
  onProblem,
}: {
  accounts: Account[];
  value: RepoAdd;
  onChange: (add: RepoAdd) => void;
  onProblem: (problem: string | null) => void;
}) {
  return (
    <div className="fields">
      <RepoPlace value={value} onChange={onChange} onProblem={onProblem} />
      <SessionsAtOnce value={value.sessionsAtOnce} onChange={(n) => onChange({ ...value, sessionsAtOnce: n })} />
      <IssuesPerGroup value={value.issuesPerGroup} onChange={(n) => onChange({ ...value, issuesPerGroup: n })} />
      {accounts.length > 1 && (
        <Field label="Account">
          {(id) => <AccountSelectInput id={id} accounts={accounts} value={value.account} onChange={(a) => onChange({ ...value, account: a })} />}
        </Field>
      )}
      <CheckField>
        <input type="checkbox" checked={value.onlyAssignedToMe} onChange={(e) => onChange({ ...value, onlyAssignedToMe: e.target.checked })} />
        Only assigned to me
      </CheckField>
    </div>
  );
}

// RepoSettings is a repo's Settings button and the modal it opens on the repo's config: folder or own clone, sessions at once,
// issues per group, account, only assigned to me, label names, skip labels, Merge and model (Auto has its own
// switch). onSave resolves once saved, or throws the reason.
// label names the button where "Settings" alone wouldn't say whose (the app's Settings lists every repo). With gear,
// the button is the gear icon (named "Settings for <repo>" unless label says otherwise), as in a repo's panel header.
// With onRemove, the modal also has Remove repo, after a confirmation. aside hides the open modal, which keeps its unsaved
// edits: on Settings' Repos tab, while another tab is open.
export function RepoSettings({
  repo,
  accounts,
  defaultModel,
  onSave,
  onRemove,
  label,
  gear = false,
  aside,
}: {
  repo: RepoState;
  accounts: Account[];
  defaultModel: Model; // what its Model's Default is now
  onSave: (repo: string, edit: RepoEdit) => Promise<void>;
  onRemove?: (repo: string) => Promise<void>;
  label?: string;
  gear?: boolean;
  aside?: boolean;
}) {
  const [open, setOpen] = useState(false);
  return (
    <>
      {gear ? (
        <button type="button" className="icon-button" aria-label={label ?? `Settings for ${repo.name}`} title="Settings" onClick={() => setOpen(true)}>
          <GearIcon />
        </button>
      ) : (
        <button type="button" aria-label={label} onClick={() => setOpen(true)}>
          Settings
        </button>
      )}
      <Modal open={open} aside={aside} onClose={() => setOpen(false)} title={`Settings for ${repo.name}`}>
        <SettingsForm repo={repo} accounts={accounts} defaultModel={defaultModel} onSave={onSave} onDone={() => setOpen(false)} />
        {onRemove && (
          <div className="danger-zone">
            <RemoveRepo name={repo.name} onRemove={onRemove} onDone={() => setOpen(false)} />
          </div>
        )}
      </Modal>
    </>
  );
}

// SettingsForm starts from the repo's saved config each time the modal opens; onDone closes it, saved or not.
function SettingsForm({
  repo,
  accounts,
  defaultModel,
  onSave,
  onDone,
}: {
  repo: RepoState;
  accounts: Account[];
  defaultModel: Model; // what its Model's Default is now
  onSave: (repo: string, edit: RepoEdit) => Promise<void>;
  onDone: () => void;
}) {
  const [edit, setEdit] = useState<Required<Omit<RepoEdit, "skipLabels" | "workerTools" | "ownClone">> & { skipLabels: string; workerTools: string }>(() => ({
    folder: repo.folder,
    sessionsAtOnce: repo.sessionsAtOnce,
    issuesPerGroup: repo.issuesPerGroup,
    account: repo.account,
    onlyAssignedToMe: repo.onlyAssignedToMe,
    labels: repo.labels,
    skipLabels: repo.skipLabels.join(", "),
    merge: repo.merge,
    autoRunsOn: repo.autoRunsOn,
    neverUseWorkers: repo.neverUseWorkers,
    workerTools: repo.workerTools.join(" "),
    workerToolInstalls: repo.workerToolInstalls,
    model: repo.model,
  }));
  const saved = repo.folder === "" ? "clone" : "folder";
  const [uses, setUses] = useState<"folder" | "clone">(saved);
  const workers = offersWorkers(repo);
  const [problem, setProblem] = useState<string | null>(null);
  const names = useContext(NamesFolders);
  const [saving, onSubmit] = usePendingSubmit(async () => {
    const skipLabels = edit.skipLabels
      .split(",")
      .map((l) => l.trim())
      .filter((l) => l !== "");
    const { workerTools: toolsText, workerToolInstalls: installs, folder, ...rest } = edit;
    // Commands its jobs need on a worker, shown only with workers, is sent only then: hidden, it stays as saved.
    // Their install commands go with it, but never from a remote device, nor does a folder or the own clone, which is sent
    // only to switch to it: the server refuses an edit that carries one (ADR 0009).
    const tools = toolNames(toolsText);
    const workerTools = workers ? { workerTools: tools, ...(names ? { workerToolInstalls: ownInstalls(tools, installs) } : {}) } : {};
    const place = !names ? {} : uses === "folder" ? { folder } : uses === saved ? {} : { ownClone: true };
    await onSave(repo.name, { ...place, ...rest, skipLabels, ...workerTools });
    onDone();
  }, setProblem);
  const label = (key: keyof Labels, name: string, hint?: string) => (
    <Field label={name} hint={hint}>
      {(id) => (
        <input
          id={id}
          type="text"
          placeholder={DEFAULT_LABELS[key]}
          value={edit.labels[key]}
          onChange={(e) => setEdit({ ...edit, labels: { ...edit.labels, [key]: e.target.value } })}
        />
      )}
    </Field>
  );
  return (
    <form onSubmit={onSubmit}>
      <div className="fields">
        <RepoFolder
          uses={uses}
          saved={saved}
          folder={edit.folder}
          cloneFolder={repo.cloneFolder}
          onUses={setUses}
          onFolder={(folder) => setEdit((e) => ({ ...e, folder }))}
          onProblem={setProblem}
        />
        <SessionsAtOnce value={edit.sessionsAtOnce} onChange={(n) => setEdit({ ...edit, sessionsAtOnce: n })} />
        <IssuesPerGroup value={edit.issuesPerGroup} onChange={(n) => setEdit({ ...edit, issuesPerGroup: n })} />
        {accounts.length > 1 && (
          <Field label="Account">
            {(id) => <AccountSelectInput id={id} accounts={accounts} value={edit.account} onChange={(a) => setEdit({ ...edit, account: a })} />}
          </Field>
        )}
        <CheckField>
          <input type="checkbox" checked={edit.onlyAssignedToMe} onChange={(e) => setEdit({ ...edit, onlyAssignedToMe: e.target.checked })} />
          Only assigned to me
        </CheckField>
        {workers && (
          <GroupField label="Where jobs run" hint="The kinds of machine Auto starts its jobs on: the first with a machine that can take one. While none that is on can, jobs wait in the queue.">
            <KindsList
              label="Where jobs run"
              value={edit.autoRunsOn}
              present={repo.machines.map((m) => m.kind)}
              never={edit.neverUseWorkers}
              macUncapped={macUncapped(repo)}
              onChange={(autoRunsOn) => setEdit({ ...edit, autoRunsOn })}
            />
          </GroupField>
        )}
        {workers && (
          <CheckField hint="Keeps everything of this repo's on the Mac: Auto's jobs, the jobs you start and terminals. Off, you can use any worker by hand, also of a kind that is off for Auto.">
            <input
              type="checkbox"
              checked={edit.neverUseWorkers}
              onChange={(e) => setEdit({ ...edit, neverUseWorkers: e.target.checked, ...(e.target.checked ? { autoRunsOn: ["mac"] } : {}) })}
            />
            Never use workers
          </CheckField>
        )}
        {workers && !edit.neverUseWorkers && repo.appMissing && (
          <p role="note" className="muted">
            The Code Factory GitHub App isn't installed on this repo, so its jobs stay off cloud workers
            {withoutCloud(edit.autoRunsOn)}.
            {repo.appMissing.installUrl && (
              <>
                {" "}
                <a href={repo.appMissing.installUrl} target="_blank" rel="noopener noreferrer">
                  Install the Code Factory GitHub App on it
                </a>
              </>
            )}
          </p>
        )}
        {workers && (
          <Field label="Commands its jobs need on a worker" hint={toolsHint(repo.toolChecks?.have ?? [])}>
            {(id) => (
              <input
                id={id}
                type="text"
                placeholder="go make"
                value={edit.workerTools}
                onChange={(e) => setEdit({ ...edit, workerTools: e.target.value })}
              />
            )}
          </Field>
        )}
        {workers && (
          <ToolInstalls
            tools={toolNames(edit.workerTools)}
            commands={edit.workerToolInstalls}
            checks={repo.toolChecks}
            never={edit.neverUseWorkers}
            onChange={(workerToolInstalls) => setEdit({ ...edit, workerToolInstalls })}
          />
        )}
        {label("ready", "Ready label")}
        {label("inProgress", "In-progress label")}
        {label("triage", "Triage label")}
        {label("human", "Human label", "On issues a person has to do. No job starts on one, even with the ready label.")}
        {label("waiting", "Waiting label", "On issues that wait for something outside the repo's issues, such as a launch. No job starts on one either.")}
        <Field label="Skip labels">
          {(id) => (
            <input id={id} type="text" placeholder="blocked, on-hold" value={edit.skipLabels} onChange={(e) => setEdit({ ...edit, skipLabels: e.target.value })} />
          )}
        </Field>
        <Field label="Merge">
          {(id) => (
            <select id={id} value={edit.merge} onChange={(e) => setEdit({ ...edit, merge: e.target.value as "ask" | "auto" })}>
              <option value="ask">Ask: wait for my Merge click</option>
              <option value="auto">Auto: merge once the gate passes</option>
            </select>
          )}
        </Field>
        <Field label="Model" hint="The model its new jobs and Claude terminals start on. Default follows Settings › Repos.">
          {(id) => (
            <select id={id} value={edit.model} onChange={(e) => setEdit({ ...edit, model: e.target.value as "" | Model })}>
              <option value="">Default ({MODEL_NAMES[defaultModel]})</option>
              <option value="opus">{MODEL_NAMES.opus}</option>
              <option value="sonnet">{MODEL_NAMES.sonnet}</option>
            </select>
          )}
        </Field>
      </div>
      {problem && <p role="alert">{problem}</p>}
      <Actions>
        <PendingButton type="submit" pending={saving} busyLabel="Saving…">
          Save
        </PendingButton>
        <button type="button" onClick={onDone}>
          Cancel
        </button>
      </Actions>
    </form>
  );
}


// withoutCloud is what the jobs of a repo with this Where jobs run do while cloud workers can't take them.
function withoutCloud(kinds: MachineKind[]): string {
  const mine = kinds.includes("my-workers");
  const mac = kinds.includes("mac");
  if (!mine) return kinds.includes("cloud-workers") ? (mac ? ": they run on the Mac" : ", and wait in the queue") : ", those you start by hand too";
  return `: they run on your own workers ${mac ? "and the Mac" : "only"}`;
}

// RemoveRepo takes the repo out of the config, after a confirmation. Its running jobs carry on; its skips are kept
// for when it is added back, with Auto off. onRemove throws the server's reason, which shows in place; onDone closes
// the modal once it is removed.
function RemoveRepo({ name, onRemove, onDone }: { name: string; onRemove: (repo: string) => Promise<void>; onDone: () => void }) {
  const [asking, setAsking] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const id = `remove-${name.replace(/[^A-Za-z0-9_-]/g, "-")}`;
  if (!asking) {
    return (
      <p>
        <button type="button" className="danger" onClick={() => setAsking(true)}>
          Remove repo
        </button>
      </p>
    );
  }
  const remove = async () => {
    setProblem(null);
    try {
      await onRemove(name);
      setAsking(false);
      onDone();
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  return (
    <p role="alertdialog" aria-labelledby={id}>
      <span id={id}>Remove {name}?</span> Its running jobs carry on, and its skips are kept if you add it back.{" "}
      <PendingButton className="danger" aria-label={`Remove ${name}`} busyLabel="Removing…" onClick={remove}>
        Remove
      </PendingButton>{" "}
      <button
        type="button"
        onClick={() => {
          setAsking(false);
          setProblem(null);
        }}
      >
        Cancel
      </button>
      {problem && <span role="alert"> {problem}</span>}
    </p>
  );
}

function SessionsAtOnce({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  return (
    <Field label="Sessions at once">
      {(id) => <input id={id} type="number" min={1} required value={value} onChange={(e) => onChange(Number(e.target.value))} />}
    </Field>
  );
}

// IssuesPerGroup is a repo's issues per group: an issue group starts from that many of its oldest available
// issues and holds at most twice that with their blockers.
function IssuesPerGroup({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  return (
    <Field label="Issues per group" hint="How many of the oldest ready issues an issue job starts from: at most twice that with their blockers.">
      {(id) => <input id={id} type="number" min={1} max={10} required value={value} onChange={(e) => onChange(Number(e.target.value))} />}
    </Field>
  );
}
