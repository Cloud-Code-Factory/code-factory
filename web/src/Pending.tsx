import { type ButtonHTMLAttributes, type FormEvent, type Ref, useCallback, useRef, useState } from "react";

// usePending runs one async call at a time: pending is true while it runs, and a run asked for meanwhile does nothing
// (the ref turns a second click away before the disabled button has rendered). It settles either way: the call's
// own error handling is unchanged, and a throw still reaches the caller.
export function usePending(): [boolean, (call: () => Promise<unknown> | void) => Promise<void>] {
  const [pending, setPending] = useState(false);
  const running = useRef(false);
  const run = useCallback(async (call: () => Promise<unknown> | void) => {
    if (running.current) return;
    running.current = true;
    setPending(true);
    try {
      await call();
    } finally {
      running.current = false;
      setPending(false);
    }
  }, []);
  return [pending, run];
}

// errorMessage is what a failed call says: an Error's message, or the thing thrown.
export function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// usePendingSubmit is usePending for a form: onSubmit stops the page from reloading and runs submit through
// usePending, and a throw from submit goes to onProblem (cleared first), so the form shows it and nothing is left
// unhandled. submit throws the server's reason; it need not catch it.
export function usePendingSubmit(
  submit: () => Promise<unknown> | void,
  onProblem: (problem: string | null) => void,
): [boolean, (e: FormEvent) => void] {
  const [pending, run] = usePending();
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      onProblem(null);
      try {
        await submit();
      } catch (err: unknown) {
        onProblem(errorMessage(err));
      }
    });
  };
  return [pending, onSubmit];
}

type PendingButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "onClick"> & {
  busyLabel: string; // what the button says while its call runs: "Starting…"
  onClick?: () => Promise<unknown> | void; // the call; the button is pending until it settles
  pending?: boolean; // pending from outside: a submit button whose form runs the call through usePending
  ref?: Ref<HTMLButtonElement>;
  busyInTitle?: boolean; // an icon button keeps its icon and says busyLabel in its title (hover) instead
  reasonFirst?: boolean; // why its call failed shows before the button, not after, so the button keeps its place at an end
};

// iconLook is the props that make a PendingButton an icon button: the square look, does as its tooltip, and its busy
// wording there too.
export const iconLook = (does: string) => ({ className: "icon-button", title: does, busyInTitle: true });

// PendingButton is a console button whose click awaits a server call. While the call is in flight it is disabled,
// aria-busy, and says busyLabel; when the call settles it is itself again. The console's calls show their own
// refusals and resolve; one that rejects all the same has its reason shown beside the button (after it, or before it with reasonFirst), until the next click.
// An icon button (busyInTitle) keeps its icon while busy, and busyLabel goes in its title.
export function PendingButton({
  busyLabel,
  onClick,
  pending = false,
  busyInTitle = false,
  reasonFirst = false,
  disabled,
  children,
  type = "button",
  title,
  ...rest
}: PendingButtonProps) {
  const [own, run] = usePending();
  const [failed, setFailed] = useState<string | null>(null);
  const busy = own || pending;
  const click = onClick
    ? () =>
        void run(async () => {
          setFailed(null);
          try {
            await onClick();
          } catch (err: unknown) {
            setFailed(errorMessage(err));
          }
        })
    : undefined;
  const reason = failed && (
    <span role="alert" title={failed}>
      {" "}
      {failed}
    </span>
  );
  return (
    <>
      {reasonFirst && reason}
      <button
        {...rest}
        type={type}
        title={busy && busyInTitle ? busyLabel : title}
        disabled={disabled || busy}
        aria-busy={busy || undefined}
        onClick={click}
      >
        {busy && !busyInTitle ? busyLabel : children}
      </button>
      {!reasonFirst && reason}
    </>
  );
}
