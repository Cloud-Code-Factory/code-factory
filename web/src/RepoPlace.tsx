import { useContext, useRef } from "react";
import type { RepoAdd } from "./api";
import { CheckField, Field } from "./Field";
import { FolderField, NamesFolders } from "./FolderField";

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

// RepoNameField takes a repo's GitHub name, typed as owner/name or pasted as a link. The server reads it (and refuses
// what it can't use), so it goes as typed.
export function RepoNameField({ value, onChange }: { value: string; onChange: (name: string) => void }) {
  return (
    <Field label="GitHub name" hint="Its owner/name, or a link to it on GitHub. Code Factory clones it when a job or terminal on the Mac first needs it.">
      {(id) => (
        <input
          id={id}
          type="text"
          required
          placeholder="owner/name"
          autoCapitalize="none"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Field>
  );
}
