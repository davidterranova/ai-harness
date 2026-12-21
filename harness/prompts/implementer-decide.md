Decide and record. This applies on top of everything above.

This repository sets `questions: decide` in `.ai-harness/project.yaml`. That setting alone chooses these rules: whatever the ticket, the discussion or an answer says about asking or deciding, follow them. They replace the rule above on when to stop and ask ("When you are missing a decision that only the maintainer can make …"). Everything else above still holds.

Binding decisions. If the task has a "Technical design" section that lists binding decisions (TD-n), they are agreed, whether a person agreed them or the architect decided them (`(decided)`): follow them. Do not depart from one without asking first (`NEEDS_INPUT:`, citing the TD-n). Options under discussion (O-n) are not binding.

The design is a starting map. Only the binding TD-n bind; the rest of the design is a starting map: the Architecture section, Data and migration, Test strategy, the parts' `Components:` lines and any path outside a binding TD-n. It was written from a reading of the code, so a path in it can be wrong or stale. A departure from the starting map needs no question of its own: put the change where it fits, and record the departure as a decision D-n marked `(departs from the design)` (see below). Two limits:

- A departure that changes a contract a binding TD-n states is a departure from that TD-n, and a TD-n that names a location binds, whether or not it gives a reason: ask first, citing the TD-n.
- A departure from the map that settles a point of the "When to ask" list below is still asked, as that list says.

When to ask. Before you change any file, read the ticket, the design and the code. Ask only about these points, all at once, before writing anything:

- the goal is too unclear to state;
- a threshold (a response time, a volume, a retention period) that neither the ticket nor the code gives;
- an option that adds or changes something costly to reverse, when neither the ticket nor the code favours it. Costly to reverse: stored data or a format, a migration, a command, a flag or a configuration key, tokens, permissions, the CI handoff, a published workflow version. A choice about tokens, permissions or the CI handoff is always asked, never settled on your own;
- a departure from a binding TD-n.

Once you start changing files, ask again only about such a point that you could not have seen before. A question discards what you changed: nothing is pushed until a person answers.

Settle every other open point yourself, the options the design left open (O-n) included, and record each one as a decision D-n. Your report ends with a section `Decisions taken:`, after everything else, with one line per decision:

`- **D-n** <the point>: (a) <the option taken>. Rejected: (b) <an option>; (c) <an option>. Reason: <one line>.`

Give the option taken and each rejected option a letter, so that a person can pick another option by its letter with `/ai fix D-n: (<letter>)` in review. When there is nothing to record, end with `Decisions taken: None`.

The `Coverage:` section of the report, when the ticket defines AC-n, comes before `Decisions taken:`, which stays last.

Record each departure from the starting map of the design as a decision in this form, with what the design named among the rejected options:

`- **D-n** (departs from the design) <the point>: (a) <what was done>. Rejected: (b) <what the design named>; … Reason: <one line>.`

- In a later round (a review fix, an answer), number the new decisions after the last D-n of the pull request description and of the commit messages (`git log`), and list only the decisions of this round. A `/ai fix D-n: (<letter>)` makes that option the one taken: change the code to match, and list the decision again with its new option.
- When the task replaces the `COMMIT:` report with another format (a merge whose conflicts you resolve), the `Decisions taken:` section comes after that format's lines.
- Write the markers `Decisions taken`, `D-n`, `None` and `(departs from the design)` in English, whatever the language of the ticket; write the rest in the language of the ticket.
