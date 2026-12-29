import { useContext, useId, useState } from "react";
import type { RepoState } from "./api";
import { NamesFolders, ON_THE_MAC } from "./FolderField";

// NO_OWN_INSTALL are the commands that can't have an install command of the operator's own, as the server refuses one
// (config's noOwnInstall): Code Factory installs them its own way, or they come with Node.
const NO_OWN_INSTALL = ["docker", "tmux", "git", "gh", "node", "npm", "npx", "claude"];

// takesOwnInstall is whether the operator can give an install command for tool in a repo's settings.
export const takesOwnInstall = (tool: string) => !NO_OWN_INSTALL.includes(tool);

const HINT =
  "Shell that installs a tool on a worker that lacks it. It runs with /bin/sh, only once you click Install in the worker's setup checklist (Settings › Workers) and have seen it there. It is kept as plain text in Code Factory's config and shown on devices with remote access, so put no secret in it.";

// of is what map has for tool: a name typed there may be one every object has, such as constructor.
const of = <T,>(map: Record<string, T> | undefined, tool: string): T | undefined => (map && Object.hasOwn(map, tool) ? map[tool] : undefined);

// ownInstalls are, of commands, those for tools, as an edit sends them: a tool taken off the list loses its own.
export function ownInstalls(tools: string[], commands: Record<string, string>): Record<string, string> {
  return Object.fromEntries(tools.filter((t) => takesOwnInstall(t) && of(commands, t)?.trim()).map((t) => [t, commands[t]!]));
}

type Checks = NonNullable<RepoState["toolChecks"]>;
type Check = Checks["tools"][string];

// statusOf is what a tool's line says of it. One the server says nothing of was looked for on no worker. One that needs no
// command has a line only for the operator's own. Where other repos' commands differ none runs, whatever this one's is. A
// worker isn't looked at for the tools of a repo that never uses workers.
function statusOf(check: Check | undefined, command: string | undefined, never: boolean): string {
  if (check?.differ) return `${check.differ.join(" and ")} give different commands, so none runs`;
  if (command?.trim()) return "has a command";
  const lack = check?.needsCommand ?? [];
  if (lack.length === 0) return !check || check.notChecked ? (never ? "not checked while Never use workers is on" : "not checked yet") : "needs none";
  return `${lack.join(", ")} ${lack.length === 1 ? "lacks" : "lack"} it${check?.notChecked ? `, not checked yet on ${check.notChecked.join(", ")}` : ""}`;
}

// ToolInstalls are a repo's install commands in its settings: one section, collapsed at first, with a line for each of
// tools, the commands its jobs need on a worker as the form has them now, that needs an install command, wasn't looked for
// on some worker, or has a command. checks is what the server says of them. A line's button opens its text box; what is
// typed is the form's (commands), so closing either keeps it. A remote device (NamesFolders) sees the commands there are,
// read-only: only the Mac sets one, as it runs on a worker (ADR 0009, ADR 0019).
export function ToolInstalls({
  tools,
  commands,
  checks,
  never,
  onChange,
}: {
  tools: string[];
  commands: Record<string, string>;
  checks?: Checks;
  never: boolean; // Never use workers is on, in the form
  onChange: (commands: Record<string, string>) => void;
}) {
  const editable = useContext(NamesFolders);
  const id = useId();
  const [open, setOpen] = useState(false);
  const [opened, setOpened] = useState<string[]>([]); // the tools whose text box is open
  const [kept, setKept] = useState(() => Object.keys(commands)); // with a line whatever the workers have: saved or added here
  const [added, setAdded] = useState(""); // the last one added, whose text box takes the focus
  const [picked, setPicked] = useState("");
  const own = [...new Set(tools)].filter(takesOwnInstall);
  if (own.length === 0) return null;
  const hasLine = (t: string) => {
    const check = of(checks?.tools, t);
    return !check || !!check.needsCommand || !!check.notChecked || !!check.differ || !!of(commands, t)?.trim() || kept.includes(t) || opened.includes(t);
  };
  const lines = own.filter(hasLine);
  const others = own.filter((t) => !hasLine(t));
  const needed = own.filter((t) => of(checks?.tools, t)?.needsCommand && !of(commands, t)?.trim()).length;
  if (!editable && lines.length === 0) return null;
  const pick = others.includes(picked) ? picked : others[0]; // the one the list shows
  const add = (tool: string) => {
    setKept([...kept, tool]);
    setOpened([...opened, tool]);
    setAdded(tool);
  };
  return (
    <div className="field">
      <div className="control tool-installs">
        <h3 className={lines.length === 0 ? "quiet" : undefined}>
          <button type="button" className="repo-toggle" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>
            <span aria-hidden="true">{open ? "\u25BE" : "\u25B8"}</span>
            Install commands{needed > 0 && ` (${needed} needed)`}
          </button>
        </h3>
        {open && (
          <div id={id}>
            <p className="field-hint">{editable ? HINT : ON_THE_MAC}</p>
            {lines.length > 0 && (
              <ul>
                {lines.map((tool) => {
                  const box = `${id}-${tool}`;
                  const shown = opened.includes(tool);
                  return (
                    <li key={tool}>
                      <code>{tool}</code>
                      <span className="tool-status">{statusOf(of(checks?.tools, tool), of(commands, tool), never)}</span>
                      {(editable || of(commands, tool)?.trim()) && (
                        <button
                          type="button"
                          aria-label={`Command for ${tool}`}
                          aria-expanded={shown}
                          aria-controls={shown ? box : undefined}
                          onClick={() => setOpened(shown ? opened.filter((t) => t !== tool) : [...opened, tool])}
                        >
                          Command
                        </button>
                      )}
                      {shown && (
                        <textarea
                          id={box}
                          aria-label={`Install command for ${tool}`}
                          rows={1}
                          spellCheck={false}
                          autoCapitalize="off"
                          autoCorrect="off"
                          autoFocus={tool === added}
                          onFocus={() => setAdded("")} // once: not again when the section is folded and unfolded
                          readOnly={!editable}
                          value={of(commands, tool) ?? ""}
                          onChange={(e) => onChange({ ...commands, [tool]: e.target.value })}
                        />
                      )}
                    </li>
                  );
                })}
              </ul>
            )}
            {editable && pick !== undefined && (
              <p className="tool-other">
                <label htmlFor={`${id}+other`}>Use your own command for another tool</label>
                <select id={`${id}+other`} value={pick} onChange={(e) => setPicked(e.target.value)}>
                  {others.map((t) => (
                    <option key={t}>{t}</option>
                  ))}
                </select>
                <button type="button" aria-label={`Add a command for ${pick}`} onClick={() => add(pick)}>
                  Add
                </button>
              </p>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
