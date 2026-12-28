import type { ReactNode } from "react";

// The icons of the buttons in the Terminals view's rows, in windows' title bars and on a repo's card: line drawings about 1em square, in the
// button's text color. They are decorative: the button carries the accessible name and the tooltip.
function RowIcon({ children }: { children: ReactNode }) {
  return (
    <svg className="icon" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

// StopIcon is a hand, its palm raised: Stop.
export function StopIcon() {
  return (
    <RowIcon>
      <path d="M7 14V6.2a1.75 1.75 0 0 1 3.5 0V11M10.5 11V4a1.75 1.75 0 0 1 3.5 0v7M14 11V5.2a1.75 1.75 0 0 1 3.5 0V12M17.5 12V8.7a1.75 1.75 0 0 1 3.5 0V15a7 7 0 0 1-7 7h-1.2a7 7 0 0 1-5.3-2.4l-4.3-5a1.75 1.75 0 0 1 2.6-2.3L7 14" />
    </RowIcon>
  );
}

// ResumeIcon is a bar and a triangle: a job's Resume. Resume starting, in the header, is a triangle alone.
export function ResumeIcon() {
  return (
    <RowIcon>
      <path d="M5 5v14M10 5l10 7-10 7z" />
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

// WINDOW_CLOSE is the look of the X at the far right of a window's title bar, whether it ends a terminal
// (CloseTerminalButton) or only closes the view of a tmux window (WindowFrame).
export const WINDOW_CLOSE = "win-btn win-close";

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
