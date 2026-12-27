// PROTOTYPE, throwaway: see variant.ts.
import { type ReactNode, useState } from "react";
import type { BlankTerminal, Job, NeedsYou } from "../api";
import { IssueLinks } from "../IssueLink";
import { waitKey } from "../NeedsYou";
import { useChipPopover } from "../popover";

export type Props = {
  items: NeedsYou[];
  jobs: Job[];
  terminals: BlankTerminal[];
  front: string | null;
  onOpen: (key: string) => void;
  actions: (j: Job) => ReactNode;
};

const jobOf = (p: Props, n: NeedsYou) => p.jobs.find((j) => j.id === n.job);

function Buttons({ p, n, after }: { p: Props; n: NeedsYou; after?: () => void }) {
  const j = jobOf(p, n);
  const key = waitKey(n);
  return (
    <span className="pn-buttons">
      {key !== p.front && (
        <button type="button" onClick={() => (p.onOpen(key), after?.())}>
          Show window
        </button>
      )}
      {j && p.actions(j)}
    </span>
  );
}

function Rows({ p, after }: { p: Props; after?: () => void }) {
  return (
    <ul className="pn-rows">
      {p.items.map((n) => (
        <li key={waitKey(n)}>
          <div className="pn-row-text">
            <div>
              <strong>{n.name}</strong> <IssueLinks repo={n.repo} numbers={jobOf(p, n)?.numbers ?? []} />{" "}
              <span className="pn-muted">{n.repo}</span>
            </div>
            <div>{n.why}</div>
          </div>
          <Buttons p={p} n={n} after={after} />
        </li>
      ))}
    </ul>
  );
}

// A: one line in the row Tile and Cascade are in, which is always there; the rest in a list over the windows.
export function VariantA(p: Props) {
  const { open, wrap, popoverId, close, button } = useChipPopover();
  const first = p.items[0];
  if (!first) return <div className="pn-line-empty" />;
  return (
    <div className="pn-line" ref={wrap} role="region" aria-label="Needs you">
      <span className="badge" data-badge aria-hidden>
        !
      </span>
      <strong className="pn-name">{first.name}</strong>
      <span className="pn-why" title={first.why}>
        {first.why}
      </span>
      <Buttons p={p} n={first} />
      {p.items.length > 1 && (
        <button {...button} className="pn-more">
          +{p.items.length - 1} more ▾
        </button>
      )}
      {open && p.items.length > 1 && (
        <div id={popoverId} className="pn-pop">
          <Rows p={p} after={close} />
        </div>
      )}
    </div>
  );
}

// B: a chip in the header, its place kept while nothing waits; the list on a click.
export function VariantB(p: Props) {
  const { open, wrap, popoverId, close, button } = useChipPopover();
  const n = p.items.length;
  return (
    <div className="pn-chip-wrap" ref={wrap} style={{ visibility: n ? "visible" : "hidden" }}>
      <button {...button} className="pn-chip">
        <span className="badge" data-badge aria-hidden>
          !
        </span>
        {n === 1 ? "1 needs you" : `${n} need you`} ▾
      </button>
      {open && n > 0 && (
        <div id={popoverId} className="pn-pop">
          <Rows p={p} after={close} />
        </div>
      )}
    </div>
  );
}

// C: the banner as a card over the windows, which folds to a pill.
export function VariantC(p: Props) {
  const [folded, setFolded] = useState(false);
  const n = p.items.length;
  if (n === 0) return null;
  if (folded)
    return (
      <button type="button" className="pn-card pn-pill" onClick={() => setFolded(false)}>
        <span className="badge" data-badge aria-hidden>
          !
        </span>
        {n === 1 ? "1 needs you" : `${n} need you`}
      </button>
    );
  return (
    <section className="pn-card" aria-label="Needs you">
      <header>
        <strong>Needs you</strong>
        <button type="button" onClick={() => setFolded(true)} aria-label="Fold" title="Fold to a pill">
          –
        </button>
      </header>
      <Rows p={p} />
    </section>
  );
}
