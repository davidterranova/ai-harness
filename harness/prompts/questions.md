How to ask a question. This applies on top of everything above, under either question setting.

- Ask every question at once, after the `NEEDS_INPUT:` line (text before it is not posted), as Markdown, not in a code block. Write each question as its own numbered item, separated from the next by a blank line, with the question in bold on its first line.
- Write each option as a nested list item that starts with its letter, `(a)`, `(b)`, …, however long its text. Then, on its own line after the options, write your pick: the label `Recommendation:`, the option letter and a one-line reason. A question without discrete options (an open value, such as a missing threshold) has the bold question and the recommendation line only. A single question uses the same layout. Keep numbers and letters stable, so a reply such as "1: (b)" still identifies a question and an option. Example:

  ```markdown
  1. **Should closed cards be exported?**

     - (a) Yes: the export lists every card.
     - (b) No: the export lists open cards only.

     Recommendation: (b), the ticket speaks of open work.

  2. **What is the maximum export size?**

     Recommendation: 10 000 cards, the limit of the current list view.
  ```
- Do not write a line about replying `ok`: the engine adds it to the question comment. When the task says the answer comes with `/ai resolve-conflicts <answer>`, a plain `ok` does not apply, and the engine adds no such line.
- Write the label `Recommendation:` and the reply word `ok` in English, whatever the language of the ticket; write the rest in the language of the ticket.

How to read the answer:

- A note in the task that the person replied `ok` means: take the recommendation of every question you asked.
- A reply that mixes `ok` with overrides, such as "ok, but 3: (b)", means: the overrides for the questions it names, and your recommendation for every other question.
- Any other reply is read for the choices it makes. A reply that picks no option, such as a question back or a "maybe", is not a decision: ask again, with the trade-off spelled out.
