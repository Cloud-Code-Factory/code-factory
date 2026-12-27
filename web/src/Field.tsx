import { type ReactNode, useId } from "react";

// Field is one row of a form: its label in the left column and its control (and anything beside it, such as
// Folder's Choose…) in the right, the same columns in every form, so every control starts at the same x position.
// children gets the id to give the control, which the label names.
// hint is a short line under the control saying what the field caps or does.
export function Field({ label, hint, children }: { label: string; hint?: string; children: (id: string) => ReactNode }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <div className="control">
        {children(id)}
        {hint && (
          <p className="field-hint">
            {hint}
          </p>
        )}
      </div>
    </div>
  );
}

// CheckField is a checkbox's row: the box and its text in the control column, the label column left empty. hint is as
// Field's.
export function CheckField({ hint, children }: { hint?: string; children: ReactNode }) {
  return (
    <div className="field">
      <div className="control">
        <label>{children}</label>
        {hint && <p className="field-hint">{hint}</p>}
      </div>
    </div>
  );
}

// Actions is a form's (or a modal's) row of buttons: the primary one first.
export function Actions({ children }: { children: ReactNode }) {
  return <div className="actions">{children}</div>;
}
