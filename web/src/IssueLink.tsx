import { Fragment } from "react";
import { issueUrl } from "./api";

// IssueLink is an issue or spec number, #N, linking to the issue on GitHub in a new tab.
export function IssueLink({ repo, number }: { repo: string; number: number }) {
  return (
    <a href={issueUrl(repo, number)} target="_blank" rel="noreferrer">
      #{number}
    </a>
  );
}

// IssueLinks is several numbers, each an IssueLink, separated by spaces.
export function IssueLinks({ repo, numbers }: { repo: string; numbers: number[] }) {
  return (
    <>
      {numbers.map((n, i) => (
        <Fragment key={n}>
          {i > 0 && " "}
          <IssueLink repo={repo} number={n} />
        </Fragment>
      ))}
    </>
  );
}
