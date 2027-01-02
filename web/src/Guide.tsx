import { type ReactNode, useCallback, useEffect, useState } from "react";
import { accountLabel } from "./Accounts";
import { createLabel, type Guide as GuideState, getGuide } from "./api";
import { DOCS } from "./docs";
import { MAC_DETAILS } from "./hash";
import { MissingLabels } from "./RepoPanel";

// Guide is the getting-started guide: one screen in place of the console, shown once after Finish setup and from the
// header's ? icon at any time. Its checklist is checked again each time it opens: the mattpocock-skills plugin
// in each account, each repo set up for the skills, and each repo's labels on GitHub. Then the workflow,
// from shaping an idea to Auto. On the Mac's own console (mac) the checklist ends with an optional test of the Mac.
export function Guide({ mac = false, onDone }: { mac?: boolean; onDone: () => void }) {
  const [g, setG] = useState<GuideState | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setG(await getGuide());
    } catch (err: unknown) {
      setProblem(err instanceof Error ? err.message : String(err));
    }
  }, []);
  useEffect(() => void load(), [load]);
  const create = async (repo: string, name: string) => {
    setProblem(null);
    try {
      await createLabel(repo, name);
    } catch (err: unknown) {
      setProblem(err instanceof Error ? err.message : String(err));
    }
    await load();
  };

  return (
    <section className="guide" aria-labelledby="guide-title">
      <h2 id="guide-title">Getting started</h2>
      <p>
        Code Factory starts work that is already labelled on GitHub. The labels come from{" "}
        <a href="https://www.aihero.dev" target="_blank" rel="noreferrer">
          Matt Pocock's skills
        </a>{" "}
        (the mattpocock-skills plugin), which you run by hand in each repo. This list shows what is ready and what is left.
      </p>
      <p>
        The <DocsLink>Code Factory docs</DocsLink> explain the queue, jobs, merging, accounts and more in full.{" "}
        <DocsLink page="prepare-your-work/">Prepare your work</DocsLink> goes through the steps below, and says what an issue
        needs if you don't use the skills.
      </p>
      {problem && <p role="alert">{problem}</p>}
      <h3>Checklist</h3>
      {g === null ? (
        !problem && <p>Checking…</p>
      ) : (
        <ul className="checklist" aria-label="Checklist">
          {g.accounts.map((a) => (
            <Item key={`plugin-${a.name}`} label={`mattpocock-skills in the ${accountName(a.name)}`} done={a.installed}>
              {a.installed ? (
                <>The plugin is installed in the {accountName(a.name)}.</>
              ) : (
                <>
                  Install the plugin in the {accountName(a.name)}: run
                  <pre>
                    {a.name && a.configDir ? `CLAUDE_CONFIG_DIR=${a.configDir} claude` : "claude"}
                    {"\n/plugin marketplace add mattpocock/skills\n/plugin install mattpocock-skills@mattpocock"}
                  </pre>
                </>
              )}
            </Item>
          ))}
          {g.repos.map((r) => (
            <Item key={`setup-${r.name}`} label={`${r.name} set up for the skills`} done={r.setUp}>
              {r.setUp ? (
                <>{r.name} has docs/agents/issue-tracker.md and triage-labels.md.</>
              ) : r.ownClone ? (
                <>
                  Open a Claude terminal in {r.name} from the console, with <strong>Claude</strong> in the repo's card under Repos, and run{" "}
                  <code>/setup-matt-pocock-skills</code> there, with the GitHub issue tracker and the default triage labels.
                  Then have it commit the files and push them to the repo's default branch.
                </>
              ) : (
                <>
                  Run <code>/setup-matt-pocock-skills</code> in Claude Code in <code>{r.folder}</code>, with the GitHub
                  issue tracker and the default triage labels.
                </>
              )}
            </Item>
          ))}
          {g.repos.map((r) => (
            <Item key={`labels-${r.name}`} label={`${r.name} labels on GitHub`} done={!r.error && r.missingLabels.length === 0}>
              {r.error ? (
                <>Couldn't read {r.name}'s labels: {r.error}</>
              ) : (
                r.missingLabels.length === 0 && <>{r.name} has the labels Code Factory needs.</>
              )}
              <MissingLabels labels={r.missingLabels} onCreate={(name) => create(r.name, name)} />
            </Item>
          ))}
          {mac && (
            <Item label="Test this Mac" optional>
              See how many sessions and implementers this Mac keeps up with, at a time when nothing runs on it. The numbers it has now work without it.{" "}
              <a href={MAC_DETAILS}>Open the Mac's details</a>
            </Item>
          )}
        </ul>
      )}
      <h3>The workflow</h3>
      <ol className="workflow" aria-label="The workflow">
        <li>
          <strong>Shape an idea:</strong> <code>/grill-with-docs</code> interviews you about the plan and updates{" "}
          <code>GLOSSARY.md</code> and the ADRs as decisions are made.
        </li>
        <li>
          <strong>Write the spec:</strong> <code>/to-spec</code> publishes it as an issue labelled{" "}
          <code>ready-for-agent</code>.
        </li>
        <li>
          <strong>Break it into tickets:</strong> <code>/to-tickets &lt;spec #&gt;</code> publishes{" "}
          <code>ready-for-agent</code> sub-issues with their blockers. Having sub-issues is what makes the spec a spec to
          Code Factory: no label says so. A spec is the lowest level with sub-issues, so an issue over several specs (a
          PRD) is never run itself. Code Factory queues a spec once one of its sub-issues is labelled ready and not
          blocked, whether or not the spec itself is labelled, unless the spec still has the triage label. It runs each
          spec with its sub-issues as <DocsLink page="concepts/jobs/">one job</DocsLink>, and keeps those sub-issues out
          of issue groups.
        </li>
        <li>
          <strong>One-off issues and bugs:</strong> <code>/triage</code> moves issues to <code>ready-for-agent</code>.
          Code Factory takes them in issue groups of up to the repo's issues per group, plus their blockers: 5 unless you
          change it in the repo's settings.
        </li>
        <li>
          <strong>Then in Code Factory:</strong> each repo's <DocsLink page="concepts/queue/">queue</DocsLink> lists its
          queue items, specs first, then issue groups. Start one by hand, or turn Auto on to start them as slots free up.
          Auto pauses while the <DocsLink page="concepts/accounts-and-usage/">account's usage</DocsLink> is at its usage cap.
          Use Skip to hold a queue item back. <DocsLink page="concepts/merging/">Merge</DocsLink> is Ask (a Merge button
          per job) until you set it to Auto.
        </li>
      </ol>
      <p>
        <button type="button" onClick={onDone}>
          Go to the console
        </button>
      </p>
    </section>
  );
}

// accountName is how the guide names an account: the default account, or the work account.
function accountName(name: string): string {
  return name === "" ? accountLabel(name) : `${accountLabel(name)} account`;
}

// DocsLink links to a page of the docs site, or to its home without one, in a new tab.
function DocsLink({ page = "", children }: { page?: string; children: ReactNode }) {
  return (
    <a href={DOCS + page} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  );
}

// Item is a line of the checklist, done or left to do; an optional one is neither, and never looks left undone.
function Item({ label, done, optional, children }: { label: string; done?: boolean; optional?: boolean; children: ReactNode }) {
  return (
    <li aria-label={label} data-done={optional ? undefined : String(done)}>
      <span className="tick" aria-hidden="true">
        {optional ? "·" : done ? "✓" : "○"}
      </span>{" "}
      <strong>{label}</strong>
      {optional && " (optional)"}
      <div>{children}</div>
    </li>
  );
}
