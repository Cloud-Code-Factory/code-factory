// HelpIcon is the getting-started guide's icon: a question mark in a circle, drawn as GearIcon is (an inline SVG about
// 1em square in the text color), as it sits beside the gear in the header. It is decorative, so the link it sits in
// carries the accessible name.
export function HelpIcon() {
  return (
    <svg
      className="icon"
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
      <circle cx="12" cy="12" r="10" />
      <path d="M9.1 9a3 3 0 0 1 5.8 1c0 2-2.9 2.6-2.9 4" />
      <path d="M12 17.5h.01" />
    </svg>
  );
}
