import { type ReactNode, useEffect, useId, useRef, useState } from "react";

// PopoverIcon is a small icon button whose popover explains something on a repo's card (why Auto is paused, what By hand on
// picks): it opens while a mouse hovers it or the keyboard focuses it, and a tap (or click) toggles it; Escape or a tap
// outside closes it. A tap focuses the button too, so focus from a pointer doesn't open it: the tap's click does.
// label is the button's accessible name, children what it draws. look picks the classes, and so the colours: paused
// (amber) or help (neutral).
type OpenedBy = "hover" | "focus" | "click";
export function PopoverIcon({ look, label, popover, children }: { look: "paused" | "help"; label: string; popover: ReactNode; children: ReactNode }) {
  const [opened, setOpened] = useState<OpenedBy | null>(null);
  const pointing = useRef(false);
  const wrap = useRef<HTMLSpanElement>(null);
  const id = useId();

  useEffect(() => {
    if (opened === null) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpened(null);
    };
    const onDown = (e: Event) => {
      if (wrap.current && !wrap.current.contains(e.target as Node))
        setOpened(null);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("mousedown", onDown);
    };
  }, [opened]);

  return (
    <span className={`${look}-icon-wrap`} ref={wrap}>
      <button
        type="button"
        className={`${look}-icon`}
        aria-label={label}
        aria-expanded={opened !== null}
        aria-describedby={opened !== null ? `${id}-tip` : undefined}
        onPointerEnter={(e) => {
          if (e.pointerType !== "touch" && opened === null) setOpened("hover");
        }}
        onPointerLeave={(e) => {
          if (e.pointerType !== "touch" && opened === "hover") setOpened(null);
        }}
        onPointerDown={() => {
          pointing.current = true;
        }}
        onFocus={() => {
          if (!pointing.current && opened === null) setOpened("focus");
        }}
        onBlur={() => {
          if (opened === "focus") setOpened(null);
        }}
        onClick={() => {
          pointing.current = false;
          setOpened((o) => (o === "click" ? null : "click"));
        }}
      >
        {children}
      </button>
      {opened !== null && (
        <span id={`${id}-tip`} role="tooltip" className={`${look}-popover`}>
          {popover}
        </span>
      )}
    </span>
  );
}
