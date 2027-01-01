import { type FormEvent, useId, useState } from "react";
import { type NightHours as Hours, saveNightHours } from "./api";
import { Actions, Field } from "./Field";
import { errorMessage } from "./Pending";

// NightHours is the wall displays' night hours, in Settings' Wall display: a switch, which applies at once, and while it is
// on the two times, saved together. hours are the ones saved, none while they are off; reload reads the settings again.
export function NightHours({ hours, reload }: { hours?: Hours; reload: () => Promise<void> }) {
  const hint = useId();
  const [edit, setEdit] = useState<Partial<Hours>>({}); // what is changed and not saved yet
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [saved, setSaved] = useState(false);
  const save = async (next: Parameters<typeof saveNightHours>[0], times: boolean) => {
    setProblem("");
    setSaved(false);
    setBusy(true);
    try {
      await saveNightHours(next);
      await reload();
      setEdit({});
      setSaved(times);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  const now = hours && { ...hours, ...edit };
  const set = (change: Partial<Hours>) => {
    setSaved(false);
    setEdit({ ...edit, ...change });
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (now) void save({ on: true, ...now }, true);
  };
  return (
    <form aria-label="Night hours" className="night-hours" onSubmit={submit}>
      <div className="choice">
        <label>
          <input type="checkbox" role="switch" checked={!!hours} disabled={busy} aria-describedby={hint} onChange={(e) => void save({ on: e.target.checked }, false)} />{" "}
          Night hours
        </label>
        <p id={hint} className="field-hint">
          Between two times, by the Mac's clock, every wall display dims after 5 minutes in which nothing starts to need you and no job starts, finishes or fails.
        </p>
        {now && (
          <div className="choice-fields">
            <Field label="From">
              {(id) => <input id={id} type="time" required disabled={busy} value={now.from} onChange={(e) => set({ from: e.target.value })} />}
            </Field>
            <Field label="To">
              {(id) => <input id={id} type="time" required disabled={busy} value={now.to} onChange={(e) => set({ to: e.target.value })} />}
            </Field>
            <Actions>
              <button type="submit" disabled={busy || (now.from === hours.from && now.to === hours.to)}>
                Save night hours
              </button>
            </Actions>
          </div>
        )}
      </div>
      {problem && <p role="alert">{problem}</p>}
      {saved && <p role="status">Saved.</p>}
    </form>
  );
}
