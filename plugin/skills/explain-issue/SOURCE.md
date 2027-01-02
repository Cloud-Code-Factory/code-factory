# Source of `explain-issue`

Written fresh here, for the explain terminal (#441): no repo had such a skill, and it is in this plugin so that
Explain works without the `mattpocock-skills` plugin.

The dispatcher types it with the issue's number and the list its row was in, `human` or `waiting`, and never the
issue's title or text: anyone may have written those. It reads issues through `scripts/issue-context.ts`, as the
implement skills do, and blockers as repos, numbers and states only (`docs/agents/trust.md`). An issue with no trusted
brief stops the implement skills, but not this one: it builds nothing, so it explains the quoted text as data.

It ends on a statement because a last message that ends in a question mark puts a Claude terminal in Needs you.

Its text is checked by `tests/explain-issue-skill.test.mjs`. What a session then says isn't tested: try it by hand on one human
and one waiting issue after a change.
