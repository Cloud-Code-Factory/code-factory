import { useContext } from "react";
import { CheckField, Field } from "./Field";
import { FolderField, NamesFolders, ON_THE_MAC } from "./FolderField";

// RepoFolder is where a repo in the config is on the Mac, in its settings: the operator's folder, or, with "Use a folder
// I already have" unticked, its own clone's place (cloneFolder), which nobody edits. uses is the choice as it stands in the form
// and saved the one in the config: where they differ, a line says what the switch does. Where the page can't name a
// folder (NamesFolders), it is read-only and there is no choice. A folder picker's failure goes to onProblem.
export function RepoFolder({
  uses,
  saved,
  folder,
  cloneFolder,
  onUses,
  onFolder,
  onProblem,
}: {
  uses: "folder" | "clone";
  saved: "folder" | "clone";
  folder: string;
  cloneFolder: string;
  onUses: (uses: "folder" | "clone") => void;
  onFolder: (folder: string) => void;
  onProblem: (problem: string | null) => void;
}) {
  const names = useContext(NamesFolders);
  const clones = "Code Factory makes this clone and looks after it.";
  return (
    <>
      {uses === "folder" ? (
        <FolderField label="Folder" kind="repo" value={folder} onChange={onFolder} onProblem={onProblem} />
      ) : (
        <Field label="Clone" hint={names ? clones : `${clones} ${ON_THE_MAC}`}>
          {(id) => <input id={id} type="text" readOnly value={cloneFolder} />}
        </Field>
      )}
      {names && (
        <CheckField hint={uses === saved ? undefined : "The next job or terminal on the Mac uses it. Those running stay where they started, and nothing is deleted."}>
          <input
            type="checkbox"
            checked={uses === "folder"}
            onChange={(e) => {
              onProblem(null);
              onUses(e.target.checked ? "folder" : "clone");
            }}
          />
          Use a folder I already have
        </CheckField>
      )}
    </>
  );
}
