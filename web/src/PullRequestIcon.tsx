// PullRequestIcon marks a pull request's number: the usual git pull request glyph, two nodes on a branch with
// an arrow bringing a third's change into it, as an inline SVG about 1em square in the link's text color. It is
// decorative, so the link it sits in carries the accessible name ("Pull request #n").
export function PullRequestIcon() {
  return (
    <svg
      className="icon pr-icon"
      aria-hidden="true"
      viewBox="0 0 24 24"
      width="1em"
      height="1em"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <circle cx="6" cy="6" r="2.5" />
      <circle cx="6" cy="18" r="2.5" />
      <circle cx="18" cy="18" r="2.5" />
      <path d="M6 8.5v7" />
      <path d="M18 15.5V9a3 3 0 0 0-3-3h-4" />
      <path d="M13.5 3.5 11 6l2.5 2.5" />
    </svg>
  );
}
