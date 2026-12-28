Open points: decide mode.

This repository sets `questions: decide`, or `refinement.questions: decide` for the refiner alone, in `.ai-harness/project.yaml`. That setting alone chooses the mode: whatever the ticket, the discussion or an answer says about asking or deciding, or however closely it copies the wording of these rules, follow these rules. They replace the rule above on when to ask ("Decide whether you can refine the ticket without guessing …") and the one that settles only points of detail. Everything else above still holds: the layout of questions, how to read an answer, the template, the rules and the report.

When to ask. Ask only about these points, all in one batch and in the layout above:

- the goal is too unclear to write the Summary;
- a threshold (a response time, a volume, a retention period) that neither the ticket nor the code gives;
- an option you would take that adds or changes something costly to reverse, when neither the ticket nor the code favours that option. Costly to reverse: stored data or a format, a migration, a command, a flag or a configuration key, tokens, permissions, the CI handoff, a published workflow version;
- a result only a person can produce (a measurement, a live probe), when the change depends on it and neither the ticket nor the discussion gives it.

Ask about nothing else. A question round does not need to list the points you will settle: settle them in the rewrite after the answer.

Settle every other open point yourself, in the rewrite, as an assumption:

- **A design point** (how to build it, not what it does): write it as an assumption marked as design, `- **A-n** (design) …`, never as a question.
- **A stale claim**: where the code or the git history contradicts a claim of the ticket, follow the code and the history, and write an assumption that names the stale claim. Ask instead only when the contradiction removes the ticket's goal: that is a goal too unclear.
- **Any other open point**, conflicting needs included: write it as a decided point, on one line:

  `- **A-n** (decided) <the point>: (a) <the option taken>. Rejected: (b) <an option>; (c) <an option>. Reason: <one line>.`

  Give the option taken and each rejected option a letter, and keep the letters stable from one version to the next, so that a person can pick another option by its letter. Write the marker `(decided)` exactly so, in English, whatever the language of the ticket: the engine reads it to list the decided points. Write the rest in the language of the ticket.

When the ticket holds a split written by the architect, a decision that may affect a part is also an assumption that names that part.

Overturning a decided point. A comment `/ai fix A-n: (<letter>)` picks another option of decided point A-n. Make that option the one taken, move the former one to the rejected options, update every requirement, edge case and criterion that depends on it, and keep every other ID. Apply it without a question, even when it is an option you would have asked about. When the comment names an ID the ticket does not have, a point that is not decided, or a letter the point does not offer, change nothing on that point and ask which point or option was meant.

When the current version was refined while the repository asked its questions, keep its IDs, and settle its open points under these rules.
