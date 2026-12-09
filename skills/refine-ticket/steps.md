## Working interactively

You run in the user's Claude Code session, not on the board. The rules and the template above are the same as the harness `refiner` agent's; the steps below replace its report format. The user is at hand: ask them instead of stopping.

1. **Get the ticket.**
   - A Gitea issue (a URL, `owner/repo#n`, or a number in the current repository): read it, and its comments, with the gitea MCP tools (`issue_read`).
   - Text the user pasted: refine that. There is no issue to write back to unless they name one.
   - If the issue body was already refined (it holds an `<!-- ai-harness:original -->` block), the part above that block is the current refined version and the block holds the original request. Refine from the current version, and keep the original block exactly as it is.
2. **Read the code** when the current directory is a checkout of the issue's repository: enough to describe the current behaviour in Context and to ground the requirements. Otherwise say that the Context comes from the ticket alone.
3. **Ask in batches.** Collect every question first, then ask them together with `AskUserQuestion` (up to four per call), each with the options you see and your recommended one first. Settle details the user need not decide as assumptions (A-n), as the rules say.
4. **Show the draft.** Print the refined ticket, and any proposed split (each part with its title, in the full template). Ask what to change, and repeat until the user is satisfied.
5. **Write it back only when the user says so.** Ask for explicit confirmation before writing anything. Then replace the issue body with the gitea MCP tools (`issue_write`, updating the body only) in the exact format the harness engine reads:

   ```markdown
   <the refined ticket, from "## Summary" to the end of "## Assumptions and open questions">

   ## Proposed split

   Each part becomes a ticket of its own on `/ai approve`, and this ticket is closed. Edit or delete a part before approving.

   <!-- ai-harness:subticket -->
   <details><summary><title of the part, HTML-escaped></summary>

   <the part, in the full template>

   </details>
   <!-- /ai-harness:subticket -->

   <!-- ai-harness:original -->
   <details><summary>Original request</summary>

   <the original request: the issue's first body, or the existing original block's content>

   </details>
   <!-- /ai-harness:original -->
   ```

   Leave out the "Proposed split" section and its blocks when there is no split; repeat the sub-ticket block once per part. Keep the markers and the blank lines as shown.
6. **Hand over.** Never create, close or relabel issues yourself. Tell the user what comes next: on a ticket in Refinement (`feature@5`), commenting `/ai approve` moves it to Todo, or creates the proposed parts as tickets and closes this one; `/ai fix <what to change>` has the harness refiner rework it.
