import { useId, useState } from "react";
import { HelpIcon } from "./HelpIcon";

// Tip explains what is beside it, out of the way until asked for: a question mark button, named "About <about>", that
// a click, a tap or the keyboard opens and closes, and its text just after the button, in the page's flow, so it is
// read next and never runs off a phone's screen.
export function Tip({ about, text }: { about: string; text: string }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <>
      <button type="button" className="tip-button" aria-label={`About ${about}`} aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        <HelpIcon />
      </button>
      <span id={id} className="tip-text" hidden={!open}>
        {text}
      </span>
    </>
  );
}
