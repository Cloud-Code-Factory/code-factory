# A repo gate check runs from the default branch, and can only block a merge

The merge gate has the same rules in every repo: checks, conflicts, review threads, a review requesting changes, and the Claude review. Some repos need one more, such as a security scanner whose check is green while its findings are still open. Rather than build each one in, a repo can commit an executable at `.code-factory/merge-gate`, its **repo gate check**, which the gate runs along with its own reads.

- **It runs from GitHub's current default branch, never the pull request's or the checkout's version.** The gate judges the pull request, so the pull request can't be what decides how strict the gate is, and code from the branch under review isn't run as part of the gate. The gate fetches the file each time and runs a temporary copy, so it must be one self-contained file, and a change to it takes effect only once merged.
- **It can only add lines.** It prints `fix: <text>` and `wait: <text>` lines, which the gate marks as the repo gate check's and adds to its own, deciding over all of them. It has no way to say pass, or to remove or answer a built-in line, so the built-in gate is the least any repo has.
- **It never passes on a failure.** When it can't be read (other than not existing), can't start, exits non-zero, runs past 2 minutes or prints anything else, the gate exits 3 with the reason. The merge skill tries once more, then ends as a stuck merge. A check that broke silently would be worse than none: the repo would believe it was still guarded.

This fits [ADR 0001](0001-code-factory-owns-its-skills.md). How a merge goes still belongs to code-factory: the skill, the gate and its decision are the same in every repo, and one generic rule handles every repo gate check's lines. What to check beyond that is the repo's, and is kept in the repo like its other rules, not in code-factory's config.

## Considered options

- **The checkout's version:** simplest, and could use other files beside it, but a pull request could then weaken or remove its own gate.
- **A user-level check in code-factory's config:** it would differ from one machine to another, and what a repo requires belongs with the repo.
- **Instructions for the skill, in the repo's docs:** the session would judge its own gate, with nothing to stop it passing by mistake.
- **Warn and go on when the check fails:** a merge can't be taken back; a stuck one only waits for the operator.

## Consequences

- A broken repo gate check on the default branch makes every merge in that repo stuck, including the pull request that repairs it. The operator merges that one by hand on GitHub.
- It reads files from the checkout at its own risk: those are the pull request's.
- A repo without one pays one extra GitHub request each time the gate is read.
