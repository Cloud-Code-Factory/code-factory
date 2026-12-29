import { createContext, useContext, useEffect, useRef, useState } from "react";
import { chooseFolder, type FolderKind } from "./api";
import { Field } from "./Field";
import { errorMessage } from "./Pending";

// CanChooseFolder says whether the server can show the folder picker (the state's canChooseFolder): a FolderField
// then has Choose… beside it.
export const CanChooseFolder = createContext(false);

// NamesFolders says whether this page may name a folder on the Mac: true on the Mac's own console, false on a remote
// device (the state's remote.remote), which the server refuses a folder from (ADR 0009). Without it, Add repo takes
// only a GitHub name, Add account isn't offered, and a FolderField shows its folder read-only, with ON_THE_MAC under it.
export const NamesFolders = createContext(true);

// ON_THE_MAC is the line a remote device shows where a folder would be named: where it changes instead.
export const ON_THE_MAC = "It changes only on the Mac, the computer that runs Code Factory.";

// FolderField is a folder typed in, or, when the server can show the folder picker, chosen with Choose… (opened at
// the folder typed so far), in a Field row: a repo's Folder, or an account's Config folder (kind says which picker). Cancel changes
// nothing; a failure goes to onProblem. One picker at a time: while it is up, Choose… is disabled, aria-busy and says Choosing….
// Where NamesFolders is false (a remote device), it shows the folder read-only, with ON_THE_MAC under it.
export function FolderField({
  label,
  kind,
  placeholder,
  value,
  onChange,
  onProblem,
}: {
  label: string;
  kind: FolderKind;
  placeholder?: string;
  value: string;
  onChange: (folder: string) => void;
  onProblem: (problem: string | null) => void;
}) {
  const canChoose = useContext(CanChooseFolder);
  const names = useContext(NamesFolders);
  const [choosing, setChoosing] = useState(false);
  // The picker answers later: if the form was cancelled or closed meanwhile, its answer goes nowhere (an add form's
  // onChange would otherwise open it again, with the chosen folder), and the request is aborted, which closes the
  // picker on the Mac (otherwise it stays up, and the next Choose… is refused while it does).
  const mounted = useRef(false);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      pending.current?.abort();
      pending.current = null;
    };
  }, []);
  const choose = async () => {
    setChoosing(true);
    onProblem(null);
    const controller = new AbortController();
    pending.current = controller;
    try {
      const folder = await chooseFolder(value, kind, controller.signal);
      if (folder !== null && mounted.current) onChange(folder);
    } catch (err: unknown) {
      if (mounted.current) onProblem(errorMessage(err));
    } finally {
      if (pending.current === controller) pending.current = null;
      if (mounted.current) setChoosing(false);
    }
  };
  if (!names) {
    return (
      <Field label={label} hint={ON_THE_MAC}>
        {(id) => <input id={id} type="text" readOnly value={value} />}
      </Field>
    );
  }
  return (
    <Field label={label}>
      {(id) => (
        <>
          <input id={id} type="text" required placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)} />
          {canChoose && (
            <button type="button" disabled={choosing} aria-busy={choosing || undefined} onClick={() => void choose()}>
              {choosing ? "Choosing…" : "Choose…"}
            </button>
          )}
        </>
      )}
    </Field>
  );
}
