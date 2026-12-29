import { useContext } from "react";
import { Field } from "./Field";
import { NamesFolders, ON_THE_MAC } from "./FolderField";

// NO_OWN_INSTALL are the commands that can't have an install command of the operator's own, as the server refuses one
// (config's noOwnInstall): Code Factory installs them its own way, or they come with Node.
const NO_OWN_INSTALL = ["docker", "tmux", "git", "gh", "node", "npm", "npx", "claude"];

// takesOwnInstall is whether the operator can give an install command for tool in a repo's settings.
export const takesOwnInstall = (tool: string) => !NO_OWN_INSTALL.includes(tool);

const PLAIN_TEXT = "It is kept as plain text in Code Factory's config and shown on devices with remote access, so put no secret in it.";
const HINT = `Optional. Shell commands that install it on a worker that lacks it, run there with /bin/sh once you have clicked Install in the worker's setup checklist and seen them. They are used in place of Code Factory's own. ${PLAIN_TEXT}`;

// ownInstalls are, of commands, those for tools, as an edit sends them: a tool taken off the list loses its own.
export function ownInstalls(tools: string[], commands: Record<string, string>): Record<string, string> {
  return Object.fromEntries(tools.filter((t) => takesOwnInstall(t) && commands[t]?.trim()).map((t) => [t, commands[t]!]));
}

// ToolInstalls are a repo's install commands in its settings: a field for each of tools, the commands its jobs need on a
// worker as the form has them now. A remote device (NamesFolders) sees those there are, read-only: only the Mac sets one,
// as it runs on a worker (ADR 0009, ADR 0019). The rows are keyed by their place, so a name still being typed keeps its row.
export function ToolInstalls({ tools, commands, onChange }: { tools: string[]; commands: Record<string, string>; onChange: (commands: Record<string, string>) => void }) {
  const editable = useContext(NamesFolders);
  const shown = [...new Set(tools)].filter((t) => takesOwnInstall(t) && (editable || commands[t]));
  return shown.map((tool, i) => (
    <Field key={i} label={`Install command for ${tool}`} hint={i > 0 ? undefined : editable ? HINT : ON_THE_MAC}>
      {(id) => (
        <textarea
          id={id}
          rows={1}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          readOnly={!editable}
          value={commands[tool] ?? ""}
          onChange={(e) => onChange({ ...commands, [tool]: e.target.value })}
        />
      )}
    </Field>
  ));
}
