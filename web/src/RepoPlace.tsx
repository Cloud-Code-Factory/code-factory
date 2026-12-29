import { useContext, useRef } from "react";
import type { RepoAdd } from "./api";
import { CheckField } from "./Field";
import { FolderField, NamesFolders } from "./FolderField";
import { RepoNameField } from "./RepoNameField";

// RepoPlace is which repo to add: its GitHub name, or, with "Use a folder I already have" ticked, its folder on the Mac.
// value holds the one chosen and never both, as the server asks (RepoAdd); changing the choice empties it. Where the page
// can't name a folder (NamesFolders), only the name is asked for. With folderOnly only the folder is: the setup wizard's,
// for now. A folder picker's failure goes to onProblem.
export function RepoPlace({
  value,
  onChange,
  onProblem,
  folderOnly = false,
}: {
  value: RepoAdd;
  onChange: (add: RepoAdd) => void;
  onProblem: (problem: string | null) => void;
  folderOnly?: boolean;
}) {
  const names = useContext(NamesFolders);
  // The picker answers later: its folder goes into the fields as they are then, not as they were when it opened.
  const latest = useRef(value);
  latest.current = value;
  const byFolder = folderOnly || (names && value.folder !== undefined);
  const choose = (folder: boolean) => {
    const { name: _name, folder: _folder, ...rest } = value;
    onProblem(null);
    onChange(folder ? { ...rest, folder: "" } : { ...rest, name: "" });
  };
  return (
    <>
      {byFolder ? (
        <FolderField label="Folder" kind="repo" value={value.folder ?? ""} onChange={(folder) => onChange({ ...latest.current, folder })} onProblem={onProblem} />
      ) : (
        <RepoNameField value={value.name ?? ""} onChange={(name) => onChange({ ...value, name })} />
      )}
      {names && !folderOnly && (
        <CheckField>
          <input type="checkbox" checked={byFolder} onChange={(e) => choose(e.target.checked)} />
          Use a folder I already have
        </CheckField>
      )}
    </>
  );
}
