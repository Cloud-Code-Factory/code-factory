import { useEffect, useState } from "react";
import { getRemoteControl, REMOTE_CONTROL_LIST } from "./api";

// How often a window whose session the server hasn't found yet asks again (Claude Code names its Remote Control
// session a little after it starts), and for how many tries.
const RETRY_MS = 20000;
const RETRIES = 15;

// OpenInClaude is a Claude window's Open in Claude: a link to its Remote Control session in the Claude app,
// https://claude.ai/code/<session>, opened in a new tab (or, on a phone with the Claude app, the app itself). Until the
// server finds the session, and when it can't, the link is the app's session list, where it shows under its name.
export function OpenInClaude({ name, of }: { name: string; of: { job: string } | { terminal: string } }) {
  const key = "job" in of ? `job:${of.job}` : `terminal:${of.terminal}`;
  const [url, setUrl] = useState(REMOTE_CONTROL_LIST);

  useEffect(() => {
    let gone = false;
    let tries = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const ask = async () => {
      tries++;
      let found = REMOTE_CONTROL_LIST;
      try {
        found = await getRemoteControl(of);
      } catch {
        /* the session list stands */
      }
      if (gone) return;
      setUrl(found);
      if (found === REMOTE_CONTROL_LIST && tries < RETRIES) timer = setTimeout(ask, RETRY_MS);
    };
    void ask();
    return () => {
      gone = true;
      clearTimeout(timer);
    };
    // of is rebuilt on every render; key names it.
  }, [key]);

  return (
    <a
      className="open-in-claude"
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`Open ${name} in Claude`}
      title={url === REMOTE_CONTROL_LIST ? "Open the Claude app's sessions, where this one shows under its name" : "Carry on in the Claude app"}
    >
      Open in Claude
    </a>
  );
}
