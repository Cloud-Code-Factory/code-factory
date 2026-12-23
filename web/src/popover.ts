import { createContext, useContext, useEffect, useId, useRef, useState } from "react";

// HeaderCovered says a phone's window full screen covers the header, which stays in the page out of reach (App.tsx):
// whatever a chip in it had open closes.
export const HeaderCovered = createContext(false);

// useChipPopover is a header chip that opens a popover (the Machines chip, the finish estimate's, Remote): a click or tap on
// the button opens and closes it, Escape closes it and returns focus to the button, and a click or tap outside wrap
// closes it, as does a window covering the header (HeaderCovered). close closes it from inside. button is the chip's props; the popover, rendered inside wrap while open, takes popoverId as its id.
export function useChipPopover() {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // Closed as it renders, not after, so it is never drawn open again when the header is back.
  const covered = useContext(HeaderCovered);
  if (covered && open) setOpen(false);
  const popoverId = `${useId()}-popover`;

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    // pointerdown as well as mousedown: iOS Safari sends no mousedown for a tap on plain content, so a phone's tap
    // outside the popover would not close it.
    const onDown = (e: Event) => {
      if (wrap.current && !wrap.current.contains(e.target as Node))
        setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open]);

  return {
    open,
    wrap,
    popoverId,
    close: () => setOpen(false),
    button: {
      ref: button,
      type: "button" as const,
      "aria-expanded": open,
      "aria-controls": popoverId,
      onClick: () => setOpen((o) => !o),
    },
  };
}
