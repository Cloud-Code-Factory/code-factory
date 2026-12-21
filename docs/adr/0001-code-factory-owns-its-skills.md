# code-factory runs its own skills, not each repo's

Each repo already has its own `/implement-issues`, `/pull-request` and `/merge`. They differ from repo to repo: one picks only issues assigned to you, another skips `waiting`, and when you name issues, both drop any issue with a blocker outside the batch. Auto needs every repo to behave the same way, and to get to a merge without handing back to you. So code-factory ships its own `implement-spec`, `implement-issues`, `pull-request` and `merge` as a plugin, loaded into each session with `--plugin-dir`. The repo skills stay for use by hand.

## Consequences

- Repo-specific rules (changelog labels, the Claude review, deploy notes) are read from each repo's `CLAUDE.md` and `docs/agents`. code-factory's config holds only what the dispatcher itself acts on.
- The dispatcher, not the skills, claims and releases work.
- `implement-spec` no longer depends on the installed `mattpocock-skills` version.
