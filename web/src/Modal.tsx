import { type MouseEvent, type ReactNode, type SyntheticEvent, useEffect, useId, useRef } from "react";
import { createPortal } from "react-dom";
import { useKeyboardFit } from "./keyboardFit";

// Modal is a native <dialog> opened with showModal(): a backdrop, focus kept inside, the page behind it inert.
// Callers only switch open. Esc and a click on the backdrop call onClose, like a Cancel button; focus goes to
// the first field on open, and back to whatever had it (the button that opened the modal) on close.
// Its children render only while it is open, so each opening starts fresh.
// On a phone it fills the screen (console.css), and while the on-screen keyboard is up it fits the space above it
// (useKeyboardFit), so its own actions and the focused field stay in view.
// aside hides it while it stays open: its children keep what they hold until it shows again.
export function Modal({
  open,
  aside = false,
  onClose,
  title,
  children,
}: {
  open: boolean;
  aside?: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
}) {
  const shown = open && !aside;
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    if (!shown || !dialog) return;
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!dialog.open) dialog.showModal();
    dialog.querySelector<HTMLElement>(FOCUSABLE)?.focus();
    return () => {
      dialog.close();
      opener?.focus();
    };
  }, [shown]);
  useKeyboardFit(ref, shown);
  // React passes a modal's events up through its portal: Esc in a modal opened from this one's content is that
  // modal's alone.
  const cancel = (e: SyntheticEvent) => {
    if (e.target !== e.currentTarget) return;
    e.preventDefault();
    onClose();
  };
  // A click on the backdrop lands on the dialog itself, outside its box; one on the box's padding is inside it. A
  // press that began inside the box (selecting a field's text) and was let go on the backdrop isn't one.
  const pressedOnBackdrop = useRef(false);
  const press = (e: MouseEvent<HTMLDialogElement>) => {
    pressedOnBackdrop.current = e.target === e.currentTarget && outside(e);
  };
  const click = (e: MouseEvent<HTMLDialogElement>) => {
    const began = pressedOnBackdrop.current;
    pressedOnBackdrop.current = false;
    if (e.target !== e.currentTarget || !began) return;
    if (outside(e)) onClose();
  };
  return createPortal(
    <dialog ref={ref} className="modal" aria-labelledby={id} onCancel={cancel} onMouseDown={press} onClick={click}>
      {open && (
        <>
          <h2 id={id}>{title}</h2>
          {children}
        </>
      )}
    </dialog>,
    document.body,
  );
}

// FOCUSABLE is what takes focus when a modal opens: its first field or button that is in the tab order (a tab bar's
// selected tab, not the first tab).
const FOCUSABLE = ["input", "select", "textarea", "button"].map((e) => `${e}:not([tabindex="-1"])`).join(", ");

// outside says whether a mouse event on the dialog is outside its box: on the backdrop.
function outside(e: MouseEvent<HTMLDialogElement>): boolean {
  const box = e.currentTarget.getBoundingClientRect();
  return e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom;
}
