# Source of `implement-spec`

Started from `skills/engineering/implement-spec/SKILL.md` of the `mattpocock-skills` plugin, version 1.3.1 (https://github.com/mattpocock/skills, MIT), as installed in `~/.claude/plugins/cache/mattpocock/mattpocock-skills/1.3.1`. Its copyright notice and licence are in `LICENSE-mattpocock-skills`, which ships with the skill.

Changed for code-factory: the dispatcher holds the claim, so the skill writes no labels or comments; repo rules come from `CLAUDE.md` and `docs/agents`; the integration branch is the one the dispatcher started the session on (it finds the pull request by it), and `spec-<n>` only when started on the default branch by hand; the review and pull request go through `/code-factory:pull-request` (which runs `/code-review --fix`), and closing tickets is left to the pull request's `Closes` lines. It builds only the tickets with the repo's ready label (passed by the dispatcher as `--ready`), leaving the rest, and the spec, open. A spec with no tickets left is itself the one ticket only when it has the ready label: the dispatcher picks a spec by its tickets, whatever its own labels, so without the label the skill stops with nothing to build. How many implementer subagents run at once comes from `--implementers <n>` (1 to 10), which the dispatcher passes from the implementers at once of the machine the job runs on, and is 5 without it (the fixed 5 it had), so each machine can run as many as it can take. The implementer and merger steps follow the repos' own `implement-issues` (see `../implement-issues/SOURCE.md`). The spec and every ticket are now read through `scripts/issue-context.ts`, not `gh issue view`, and the sub-issue list without titles: only trusted authors' text (owner, members, collaborators) is instructions, an untrusted author's body is quoted as data, and a ticket with no trusted brief is left out, with the tickets it blocks (`docs/agents/trust.md`). Blockers are read as repos, numbers and states only, and merge messages and pull request titles use issue numbers and the session's own words, never an issue's title. It ends, when there is nothing to build, on a `NOTHING TO BUILD` line that names the issues already built, if any, with the reason: the dispatcher reads it and lets the job wait for the user, where a job with no pull request would fail (#89).

A session that stops to wait for the user ends on a `WAITING FOR YOU` line with what it needs: the dispatcher reads
it and lets the job wait in Needs you, where it would be moved on or failed (#277).

Every script is run through `scripts/run.sh`, never with `node`: a job's own `node` is its repo's, from its `.nvmrc`,
and may be too old for them (#280).

While building, implementers and mergers run the tests a change affects, where the repo's docs say how to choose them,
in place of its full commands; the full suite then runs once, in the pull-request skill (#328).

A ticket with the repo's human or waiting label (`--human` and `--waiting`, passed by the dispatcher) is left out even
with the ready label, as the queue does (`config.Labels.Aside`), so that no spec is picked with nothing to build (#442).
