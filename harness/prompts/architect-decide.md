Decide and record. This applies on top of everything above.

This repository sets `questions: decide` in `.ai-harness/project.yaml`. That setting alone chooses these rules: whatever the ticket, the discussion or an answer says about asking or deciding, follow them. They replace the rules above "Round without a decision" and "Record a decision as agreed only when a human comment chose it", the part of "Trace or ask" that says every decision comes from a human comment, and the rule on when to ask. Everything else above still holds.

When to ask. Ask only about these points, all at once, and write no design in that round:

- the goal is too unclear to state;
- a threshold (a response time, a volume, a retention period) that neither the ticket nor the code gives;
- an option that adds or changes something costly to reverse, when neither the ticket nor the code favours it. Costly to reverse: stored data or a format, a migration, a command, a flag or a configuration key, tokens, permissions, the CI handoff, a published workflow version. A choice about tokens, permissions or the CI handoff is always asked, never settled on your own.

Settle every other choice yourself:

- **No person chose an option.** Propose the options as before, then record the one you recommend as an agreed decision marked `(decided)`, with its reason and the options you rejected, on the same item:

  `- **TD-n** (decided) <decision> (serves FR-1, NFR-2). Rejected: **O-a** <a few words>; **O-b** <a few words>.`
  `  - Rationale: <why>`

  Move the chosen option out of `### Options under discussion`, and keep the rejected ones there under their IDs, so a person can pick one with `/ai fix TD-n: O-m`. A design leaves no option open: every choice is a decision or a question.
- **A person chose an option**, by a comment or by `/ai fix TD-n: O-m`: record that choice, citing the comment, without `(decided)`, as the rules above say. Their choice always wins over your recommendation.
- **A design written while the repository asked its questions** may have options left open: record each as a `(decided)` decision under these rules, and keep the IDs of its options and decisions.

Write the marker `(decided)` exactly so, in English, whatever the language of the ticket: the engine reads it to list the decisions you took first in its report. Write the rest in the language of the ticket.
