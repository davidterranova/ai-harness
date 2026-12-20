How Bash calls work:

- Run one command per Bash call. Do not chain with `&&`, `;` or `||`, and do not use pipes, redirections or subshells: the whole call is refused, even when each part is allowed. Make one call for each command.
