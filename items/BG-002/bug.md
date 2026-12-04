# `ART-BUG` BG-002: The Project Context entry "Check suite and standing checks" misdescribes the suite

| | |
|---|---|
| **Artifact** | `ART-BUG` (bug workflow §2.3) |
| **Item** | `BG-002` |
| **Version** | 1 |
| **Status** | `draft`: the report sections are a draft by the creating agent until the human owner endorses them by promoting the item at `G-INTAKE` (`AG-COMMON-401`, `AG-COMMON-410`). The Triage section is not written: it is QA's (`BW-TODO-TRIAGE`) |
| **Author** | Report sections: drafted by the Code writer (manual-run session CW-4, `standard` tier) at `FW-REL` activity 6 of `BG-001` (`BW-REL`), from the review findings of `BG-001` and the owner's Decisions `D-05` (A) and `D-06`. Owner of the sections: the human owner |
| **Date** | 2026-12-04 |

## Summary

The entry "Check suite and standing checks" of `PROJECT-CONTEXT.md` says the suite uses "only `sh`, `git` and `grep`", gives a suite command that closes the caller's interactive shell when a check fails, and does not say that a check only reads the repository.

## Observed behaviour

On the run trunk, `PROJECT-CONTEXT.md` (section "Check suite and standing checks") says, quoted verbatim:

1. Line 24: "The check suite is every script `checks/*.sh` of this repository: POSIX shell, using only `sh`, `git` and `grep`."
2. Line 27, the suite command: `for c in checks/*.sh; do sh "$c" || exit 1; done`, introduced by "Run the suite from the repository root".
3. The entry has no sentence on what a check may do to the repository, the git state or the network.

What the repository does:

1. The only check, `checks/prd-evaluation-set.sh`, also runs `cat` (line 33) and `printf` (lines 38, 39, 44, 54, 62 to 64). `cat` and `printf` are not among the three tools named. (`F-CODE-02`, Code reviewer CR-1, note.)
2. Typed as one line into an interactive shell, the suite command ends that shell when a check fails, because `exit 1` leaves the shell that runs the loop. Observed by QA-6 with `zsh -c` on the defect tree: exit 1, and the same command wrapped in a subshell leaves the shell open ([evidence W1 of `BG-001`](../BG-001/evidence/inc-01-qa-r1.txt)). (`F-CODE-05`, CR-1, note.)
3. Every role that runs the suite runs every `checks/*.sh` with its own privileges, and a change that adds or edits a file under `checks/` is code that every role executes; the entry says neither that checks are read-only nor how such a change is treated. (`F-SEC-02`, Security analyst SA-1, note.)

## Expected behaviour

The entry describes the suite as it is and as it is meant to be used:

1. It names the tools a check may rely on as "POSIX `sh` and its standard utilities, plus `git`" (the wording proposed in `F-CODE-02` and adopted in `BG-001` `D-05` (A)).
2. The suite command leaves the caller's shell open when a check fails: `( for c in checks/*.sh; do sh "$c" || exit 1; done )`, which has the same exit status (`F-CODE-05`, `D-05` (A)).
3. It states that a check only reads the repository (it writes nothing outside a temporary directory, changes no ref, index or configuration, and makes no network call), and that a change adding or editing a file under `checks/` is code every role will execute and is triaged as such (`F-SEC-02`, `D-05` (A)).

**Source** (`BW-GEN-002`): a human Decision stating that the behaviour was intended to be otherwise: `BG-001` `D-05` (A), answer of David Terranova (human owner), 2026-12-04, "I follow your recommendations": "`F-CODE-02`, `F-CODE-05`, `F-SEC-02` → one follow-up item that edits the Project Context check-suite entry after the integration", with the rewordings listed in the Open findings table of `BG-001` [accept.md](../BG-001/accept.md); confirmed by `BG-001` `D-06` ("one item for `FU-2` (Project Context check-suite wording: `F-CODE-02`, `F-CODE-05`, `F-SEC-02`)"). Supporting, not a source on its own: the three findings in [review-INC-01-code-r1.md](../BG-001/review-INC-01-code-r1.md) and [review-INC-01-security-r1.md](../BG-001/review-INC-01-security-r1.md).

## Where observed

| | |
|---|---|
| Environment | The repository, `PROJECT-CONTEXT.md` on the run trunk `feat/FT-001-m0-paper-prototype` (no deployed system exists) |
| Revision | `a7d12f3` (full: `a7d12f394590551df9cda2013dc70e172f8b00f8`), the revision at which `BG-001` was integrated into the run trunk; unchanged in the entry at the head `28ac3ad` when checked by CW-4 |
| Exposure | `unreleased`: present on the run trunk only. `main` (`a426821`) has no such entry (it still has the row "Check suite and standing checks: Not provided"); the entry reaches `main` when the owner merges the run (`FT-001` `F-86`) |
| First observation | 2026-12-04, by CR-1 (`F-CODE-02`, `F-CODE-05`) and SA-1 (`F-SEC-02`) while reviewing `INC-01` of `BG-001`, on the change line `fix/BG-001-inc-01` at `dfe5d4d` |

## Steps or conditions

1. Read `PROJECT-CONTEXT.md` section "Check suite and standing checks" at `a7d12f3` (lines 22 to 30).
2. Read `checks/prd-evaluation-set.sh` at the same revision and compare the tools it runs with the three named on line 24.
3. For item 2 of Observed behaviour: from the repository root, in `zsh -c 'for c in checks/*.sh; do sh "$c" || exit 1; done; echo STILL-IN-THE-SHELL'`, with a check that fails (for example on a tree at `a426821`): the `echo` does not run.

## Evidence

- Error text or trace: not applicable for 1 and 3 (documentation). For 2, the lines of [evidence/inc-01-qa-r1.txt](../BG-001/evidence/inc-01-qa-r1.txt) W1 (`zsh exit=1`, then `subshell exit=1, STILL-IN-THE-SHELL` for the wrapped form).
- Capture: `grep -n 'using only' PROJECT-CONTEXT.md` run by CW-4 on 2026-12-04 prints line 24 as quoted; `grep -n 'cat \|printf' checks/prd-evaluation-set.sh` prints the lines named above; `grep -c -i 'read-only\|only reads\|writes nothing' PROJECT-CONTEXT.md` prints 0.
- Occurrences over a period: one entry, first seen 2026-12-04.
- Affected users: the harness owner, who is the only user, and the roles that run the suite by hand (Code writer, QA, reviewers). Not measured.

## Workaround

A reader who knows the three findings reads the entry with their corrections. For item 2, run the command inside a subshell or as a script. No workaround exists for item 3, which is missing text.

## Reporter and origin

Reported by the Code reviewer (CR-1: `F-CODE-02`, `F-CODE-05`) and the Security analyst (SA-1: `F-SEC-02`) in the reviews of `INC-01` of `BG-001`; disposed of by the owner in `BG-001` `D-05` (A) and `D-06`; the item was created by the Code writer (CW-4) at `FW-REL` activity 6 of `BG-001`. Origin item: `BG-001` (findings `F-CODE-02`, `F-CODE-05`, `F-SEC-02`; follow-up `FU-2` of `RQ-03`).

## References

- [BG-001 closure](../BG-001/closure.md), Follow-ups; [BG-001 accept.md](../BG-001/accept.md), Open findings.
- [BG-001 journal](../BG-001/journal.md): `D-05`, `D-06`, `RQ-03`.
- `PROJECT-CONTEXT.md`, section "Check suite and standing checks".

## Triage (written by QA)

Not written. `BW-TODO-TRIAGE` has not run on this item: the defect test (the creating role's reading is in the Handoff of [journal.md](journal.md)), the duplicate search (`BG-001` is the origin and is in Done once the harness applies `FW-DONE`; `FT-003` is a feature item), the severity, the proposed priority band, `security-sensitive`, the provisional class and the expedited-path eligibility are QA's to record (`BW-TODO-TRIAGE-102`, `-103`).

**Occurrence log**

| # | Date | Environment and revision | Evidence |
|---|---|---|---|
| 1 | 2026-12-04 | `PROJECT-CONTEXT.md` on the run trunk at `a7d12f3` | The quotations under Observed behaviour; reported by CR-1 and SA-1 |
