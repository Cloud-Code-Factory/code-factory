import { type KeyboardEvent, useEffect, useId, useState } from "react";
import { getGitHubRepos, type GitHubRepo } from "./api";
import { Field } from "./Field";
import { errorMessage } from "./Pending";

// SHOWN is how many repos the list shows at once: a long one is searched whole, and drawn only this far.
const SHOWN = 100;

// RepoNameField takes a repo's GitHub name: picked from the repos gh's sign-in can push to, which it reads when it
// appears and searches as you type, or typed as owner/name or pasted as a link, whether or not the list has it, or has
// come. The server reads the name (and refuses what it can't use), so it goes as typed. A repo already added is marked
// and can't be picked.
// It is a combobox: the arrows move through the list, Enter picks, Escape closes the list. The list is part of the form
// and stays open when the field loses focus: closing it would move the button being clicked.
export function RepoNameField({ value, onChange }: { value: string; onChange: (name: string) => void }) {
  const { repos, problem } = useGitHubRepos();
  const [open, setOpen] = useState(true);
  const [active, setActive] = useState(-1); // the highlighted option's place in shown; -1: none
  const listId = useId();
  const optionId = (i: number) => `${listId}-${i}`;

  const matches = repos ? search(repos, value) : [];
  const shown = open ? matches.slice(0, SHOWN) : [];
  const expanded = shown.length > 0;

  useEffect(() => {
    if (active >= 0) document.getElementById(`${listId}-${active}`)?.scrollIntoView?.({ block: "nearest" });
  }, [active, listId]);

  const show = (on: boolean) => {
    setOpen(on);
    setActive(-1);
  };
  const pick = (repo: GitHubRepo) => {
    if (repo.added) return;
    onChange(repo.name);
    show(false);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return;
    const highlighted = shown[active];
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!expanded) return show(true);
      const last = shown.length - 1;
      setActive(e.key === "ArrowDown" ? (active >= last ? 0 : active + 1) : active <= 0 ? last : active - 1);
    } else if (e.key === "Enter" && highlighted) {
      e.preventDefault();
      pick(highlighted);
    } else if (e.key === "Escape" && expanded) {
      e.preventDefault(); // the list's, not the dialog's
      show(false);
    }
  };

  return (
    <Field label="GitHub name" hint="Pick one, or give its owner/name or a link to it on GitHub. Code Factory clones it when a job or terminal on the Mac first needs it.">
      {(id) => (
        <>
          <input
            id={id}
            type="text"
            role="combobox"
            aria-autocomplete="list"
            aria-expanded={expanded}
            aria-controls={expanded ? listId : undefined}
            aria-activedescendant={shown[active] ? optionId(active) : undefined}
            required
            placeholder="owner/name"
            autoCapitalize="none"
            autoComplete="off"
            autoCorrect="off"
            spellCheck={false}
            value={value}
            onChange={(e) => {
              onChange(e.target.value);
              show(true);
            }}
            onClick={() => setOpen(true)}
            onKeyDown={onKeyDown}
          />
          {expanded && (
            <ul id={listId} role="listbox" aria-label="Repos you can push to" className="repo-options" tabIndex={-1}>
              {shown.map((repo, i) => (
                <li
                  key={repo.name}
                  id={optionId(i)}
                  role="option"
                  aria-selected={i === active}
                  aria-disabled={repo.added || undefined}
                  onMouseDown={(e) => e.preventDefault()} // the field keeps the focus
                  onClick={() => pick(repo)}
                >
                  <span>{repo.name}</span>
                  {repo.added && (
                    <>
                      {" "}
                      <span className="repo-added">Added</span>
                    </>
                  )}
                </li>
              ))}
            </ul>
          )}
          <p role="status" className="field-hint repo-list-status">
            {problem !== null
              ? `Couldn't list the repos you can push to. You can still type a name or paste a link.\n${problem}`
              : !repos
                ? "Listing the repos you can push to…"
                : open && status(repos.length, matches.length)}
          </p>
        </>
      )}
    </Field>
  );
}

// useGitHubRepos reads the repos to pick from when its component appears: repos is null until they are there, and problem
// why they couldn't be read. Leaving ends the reading.
function useGitHubRepos(): { repos: GitHubRepo[] | null; problem: string | null } {
  const [repos, setRepos] = useState<GitHubRepo[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    getGitHubRepos(signal).then(
      (list) => signal.aborted || setRepos(list),
      (err: unknown) => signal.aborted || setProblem(errorMessage(err)),
    );
    return () => controller.abort();
  }, []);
  return { repos, problem };
}

// search is the repos whose owner/name has text in it, in any letter case, in the order given.
function search(repos: GitHubRepo[], text: string): GitHubRepo[] {
  const wanted = text.trim().toLowerCase();
  return repos.filter((r) => r.name.toLowerCase().includes(wanted));
}

// status says how many of the repos listed match what is typed, and what to do when none does.
function status(listed: number, matching: number): string {
  if (listed === 0) return "GitHub lists no repos you can push to. Type a name or paste a link.";
  if (matching === 0) return "No repo in the list matches. A full owner/name or a link works too.";
  if (matching > SHOWN) return `The first ${SHOWN} of ${matching} repos. Type to search them all.`;
  return matching === 1 ? "1 repo" : `${matching} repos`;
}
