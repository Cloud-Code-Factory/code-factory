// CloudIcon marks what runs on a worker, whichever kind of worker it is: a cloud before the name of a window or a
// running job, in the console and on the wall display. It is an inline SVG about 1em square in the text's color.
// Nothing without a worker: what runs on this machine has no icon.
//
// It is decorative where the worker is named beside it, in text or in the accessible name. Where it isn't (an unowned
// tmux window's title bar and Windows list row), spoken gives it the tooltip's words for a screen reader. tooltip is
// false on a taskbar button, whose own tooltip names the worker.
export function CloudIcon({ worker, spoken = false, tooltip = true }: { worker?: string; spoken?: boolean; tooltip?: boolean }) {
  if (!worker) return null;
  const says = `Runs on the worker ${worker}`;
  return (
    <span className="cloud" title={tooltip ? says : undefined} {...(spoken ? { role: "img", "aria-label": says } : { "aria-hidden": true })}>
      <svg className="icon" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
        <path d="M7 19a5 5 0 0 1-.6-9.96A6 6 0 0 1 18 10.1 4.5 4.5 0 0 1 17.5 19z" />
      </svg>
    </span>
  );
}
