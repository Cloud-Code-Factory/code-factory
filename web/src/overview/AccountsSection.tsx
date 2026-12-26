import type { Account } from "../api";
import { accountName, usageLeft } from "../sharedWords";

// left is the percentage left of each of a's usage windows, rounded as the wall display's summary rounds it.
const left = (a: Account) =>
  a.usage.map((u) => ({ window: u.window, percent: Math.round(Math.min(Math.max(100 - u.usedPercentage, 0), 100)) }));

// AccountsSection is every account with what is left of its usage windows. One at its usage cap, or that can't start
// jobs, stands out and says why, in the server's words. signIn has loginEnded's words too, so that isn't said twice.
export function AccountsSection({ accounts }: { accounts: Account[] }) {
  if (accounts.length === 0) return null;
  return (
    <section aria-labelledby="overview-accounts">
      <h2 id="overview-accounts">Accounts</h2>
      <ul className="overview-lines">
        {accounts.map((a) => {
          const why = [a.signIn ?? a.loginEnded, a.setup, a.capped].filter(Boolean);
          return (
            <li key={a.name} data-attention={why.length > 0 || undefined}>
              <strong>{accountName(a.name)}</strong> <span>{usageLeft(left(a))}</span>
              {why.map((w) => (
                <p key={w}>{w}</p>
              ))}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
