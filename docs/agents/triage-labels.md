# Triage Labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the actual label strings used in this repo's issue tracker.

| Label in mattpocock/skills | Label in our tracker | Meaning                                  |
| -------------------------- | -------------------- | ---------------------------------------- |
| `needs-triage`             | `needs-triage`       | Maintainer needs to evaluate this issue  |
| `needs-info`               | `needs-info`         | Waiting on reporter for more information |
| `ready-for-agent`          | `ready-for-agent`    | Fully specified, ready for an AFK agent  |
| `ready-for-human`          | `ready-for-human`    | Requires human implementation            |
| `wontfix`                  | `wontfix`            | Will not be actioned                     |

One more label is our own, with no role in the skills:

- **`waiting`**: specified, but something else has to happen first, such as a launch. A comment on the issue says what. It replaces
  `ready-for-agent` or `ready-for-human`, so no job starts on it; once that has happened, the maintainer puts the ready label back.
  When the wait is for another issue in this repo, keep the ready label and block the issue with that one instead.

**A spec doesn't get the ready label** in this repo, whatever a skill such as `/to-spec` says: its tickets' labels decide when it is
built. Publish the spec without `ready-for-agent`, and put the label on the tickets `/to-tickets` makes. The queue holds out a ready
issue that has no sub-issues and reads as a spec (both a `User Stories` and an `Implementation Decisions` heading), but a spec written
some other way would be built as a plain issue.

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), use the corresponding label string from this table.

Edit the "Label in our tracker" column to match whatever vocabulary you actually use.
