import type { ReactNode } from "react";

// The icons of the buttons in the Terminals view's rows and on a repo's card: line drawings about 1em square, in the
// button's text color. They are decorative: the button carries the accessible name and the tooltip.
function RowIcon({ children }: { children: ReactNode }) {
  return (
    <svg className="icon" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

// StopIcon is a filled square: Stop.
export function StopIcon() {
  return (
    <RowIcon>
      <rect x="5" y="5" width="14" height="14" rx="2" fill="currentColor" />
    </RowIcon>
  );
}

// CloseIcon is an X: Close and Dismiss.
export function CloseIcon() {
  return (
    <RowIcon>
      <path d="M5 5l14 14M19 5 5 19" />
    </RowIcon>
  );
}

// WindowButton brings a window to the front, as an icon: a window with its title bar. does is its tooltip, such as
// "Show window", and of what its accessible name adds to that: the row's name, or "#n".
export function WindowButton({ does, of, onClick }: { does: string; of: string; onClick: () => void }) {
  return (
    <button type="button" className="icon-button" aria-label={`${does} ${of}`} title={does} onClick={onClick}>
      <RowIcon>
        <rect x="3" y="4" width="18" height="16" rx="2" />
        <path d="M3 9h18" />
      </RowIcon>
    </button>
  );
}
