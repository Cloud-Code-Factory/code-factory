import { useEffect, useState } from "react";
import { type ClaudeFolder, getSetupClaudeFolders } from "./api";
import { PendingButton, usePendingSubmit } from "./Pending";

// Adding a named account, as the setup wizard's Claude account step and Settings' Add account both introduce it: what
// it takes (AboutAddingAccounts), and the Claude config folders already on the Mac, to add with one click (FoundFolders).

// AboutAddingAccounts says that a name is enough, also for an account that never had a config folder of its own.
export function AboutAddingAccounts() {
  return (
    <p>
      Give the account a name: Code Factory makes its folder and signs it in. An account you've used until now by signing
      out and in again in Claude Code has no folder of its own, so add it by name too. Do the same for one you've used only
      in the Claude desktop app or on claude.ai.
    </p>
  );
}

// FolderLook is the look for Claude config folders: under way, what it found, or failed, when nobody can say there are
// none.
export type FolderLook = { kind: "looking" } | { kind: "found"; folders: ClaudeFolder[] } | { kind: "failed" };

// useFolderLook looks once, as the component using it first shows. The folders the config's accounts use are left out by
// the server, which knows the home folder.
export function useFolderLook(): FolderLook {
  const [look, setLook] = useState<FolderLook>({ kind: "looking" });
  useEffect(() => {
    let live = true;
    getSetupClaudeFolders().then(
      (folders) => live && setLook({ kind: "found", folders }),
      () => live && setLook({ kind: "failed" }),
    );
    return () => {
      live = false;
    };
  }, []);
  return look;
}

// FoundFolders offers the folders a look found, each as an account to add with one click, under the name made from its
// folder's name or one the user types; a suggested name in names (those taken) starts empty. onAdd adds one, or throws
// why not, shown beside that folder. With none to offer it says so; while looking, or when the look failed, nothing.
export function FoundFolders({ look, names, onAdd }: { look: FolderLook; names: string[]; onAdd: (name: string, configDir: string) => Promise<void> | void }) {
  if (look.kind !== "found") return null;
  if (look.folders.length === 0) return <p>No other Claude folder was found on the Mac: a name is all that's needed to add an account.</p>;
  return (
    <div>
      <p>Found on the Mac: Claude config folders already used through CLAUDE_CONFIG_DIR. Add the ones jobs should run on.</p>
      <div className="fields">
        {look.folders.map((f) => (
          <FoundFolder key={f.configDir} folder={f} suggested={names.includes(f.suggestedName) ? "" : f.suggestedName} onAdd={onAdd} />
        ))}
      </div>
    </div>
  );
}

function FoundFolder({ folder, suggested, onAdd }: { folder: ClaudeFolder; suggested: string; onAdd: (name: string, configDir: string) => Promise<void> | void }) {
  const { configDir } = folder;
  const [typed, setTyped] = useState<string>();
  const [problem, setProblem] = useState<string | null>(null);
  const name = typed ?? suggested;
  const [adding, onSubmit] = usePendingSubmit(() => onAdd(name.trim(), configDir), setProblem);
  return (
    <form onSubmit={onSubmit}>
      {/* a Field row: the folder in the label column, its account name and Add in the control column */}
      <fieldset className="field found-folder" aria-label={`Found ${configDir}`}>
        <code>{configDir}</code>
        <div className="control">
          <input type="text" aria-label={`Name for ${configDir}`} placeholder="account name" value={name} onChange={(e) => setTyped(e.target.value)} />
          <PendingButton type="submit" aria-label={`Add ${configDir}`} pending={adding} busyLabel="Adding…">
            Add
          </PendingButton>
        </div>
        {problem && <p role="alert">{problem}</p>}
      </fieldset>
    </form>
  );
}
