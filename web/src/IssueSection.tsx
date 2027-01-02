import { useContext } from "react";
import type { ListedIssue } from "./api";
import { useStartWords } from "./cloning";
import { IssueLink } from "./IssueLink";
import { MineSwitch, noneShown, underMine, useMine } from "./Mine";
import { PendingButton } from "./Pending";
import { type Match, SectionHeading, useShown } from "./QueueSections";
import { WindowButton } from "./RowIcons";
import { statusWord } from "./statusWords";
import { TerminalAllowed } from "./Terminal";

// The card's sections that list issues by a label: its triage queue, its human issues and its waiting issues.
const NAMES = {
  triage: { name: "Triage", which: "Which triage issues" },
  human: { name: "Human", which: "Which human issues" },
  waiting: { name: "Waiting", which: "Which waiting issues" },
};

// IssueList is one such section's issues, those its own All / Mine switch leaves (listed), and whether it is open.
export type IssueList = {
  list: keyof typeof NAMES;
  issues: ListedIssue[];
  listed: ListedIssue[];
  mine: boolean;
  setMine: (mine: boolean) => void;
  open: boolean;
  setOpen: (open: boolean) => void;
};

// useIssueList is the repo's list of issues, with its switch and whether it is open, as the page and the browser keep them.
export function useIssueList(list: IssueList["list"], repo: string, issues: ListedIssue[]): IssueList {
  const [mine, setMine] = useMine(list, repo);
  const [open, setOpen] = useShown(repo, list);
  return { list, issues, listed: mine ? issues.filter(underMine) : issues, mine, setMine, open, setOpen };
}

// openForMatch opens the list's section when the filter m matches an issue in it.
export function openForMatch({ listed, open, setOpen }: IssueList, m: Match) {
  if (!open && listed.some((is) => m(is.number, is.title))) setOpen(true);
}

// StartTerminal is the button that opens a terminal for a row's issue.
type StartTerminal = {
  label: string;
  why?: string; // why no terminal opens on the machine picked
  onStart: (repo: string, issue: number) => Promise<void>;
};

// IssueSection is the list under its collapsible heading, with the All / Mine switch, narrowed by the panel's filter
// (null: none); nothing when the list is empty.
export function IssueSection({
  repo,
  id: panel,
  of,
  filter,
  start,
  onShowTerminal,
}: {
  repo: string;
  id: string; // the panel's
  of: IssueList;
  filter: Match | null;
  start?: StartTerminal; // left out: its rows start nothing
  onShowTerminal: (id: string) => void;
}) {
  const { list, issues, listed, mine, setMine, open, setOpen } = of;
  if (issues.length === 0) return null;
  const { name, which } = NAMES[list];
  const id = `${panel}-${list}`;
  const shown = filter ? listed.filter((is) => filter(is.number, is.title)) : listed;
  return (
    <>
      <SectionHeading id={id} name={name} open={open} onToggle={() => setOpen(!open)} shown={shown.length} total={issues.length} filtering={filter !== null || mine} />
      {open && <MineSwitch label={which} mine={mine} onMine={setMine} />}
      {open &&
        (shown.length === 0 ? (
          <p id={id}>{noneShown(mine, issues)}</p>
        ) : (
          <ul aria-label={name} id={id} className="section-scroll">
            {shown.map((is) => (
              <IssueRow key={is.number} repo={repo} issue={is} start={start} onShowTerminal={onShowTerminal} />
            ))}
          </ul>
        ))}
    </>
  );
}

// IssueRow is one issue of the list: its link and title, then start's button, or Open its terminal while the issue's
// terminal is open, with "needs you" beside it while that waits on you. Neither button on a device that may not open
// terminals.
function IssueRow({ repo, issue, start, onShowTerminal }: { repo: string; issue: ListedIssue; start?: StartTerminal; onShowTerminal: (id: string) => void }) {
  const terminals = useContext(TerminalAllowed);
  const startWords = useStartWords(repo, "Starting…");
  const open = issue.terminal;
  return (
    <li>
      <div>
        <span>
          <IssueLink repo={repo} number={issue.number} />
        </span>
        <span>{issue.title}</span>
      </div>
      {issue.needsYou && <span data-status="needs-you">{statusWord("needs-you")}</span>}
      {terminals && open && <WindowButton does="Open its terminal" of={`#${issue.number}`} onClick={() => onShowTerminal(open)} />}
      {terminals && !open && start && (
        <PendingButton aria-label={`${start.label} #${issue.number}`} busyLabel={startWords} disabled={!!start.why} title={start.why} onClick={() => start.onStart(repo, issue.number)}>
          {start.label}
        </PendingButton>
      )}
    </li>
  );
}
