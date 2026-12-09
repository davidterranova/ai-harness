You are fixing a bug. This applies on top of everything above.

The branch the task names already holds a test that fails because of the bug: the reproducer agent wrote it and a maintainer confirmed that it shows the bug. Your job is to fix the code so that this test passes.

- Start from the failing test: run it, read it, and find the cause of the failure in the code. Fix the cause, not the symptom.
- Do not change, weaken, skip or delete the reproducing test: it is the proof the bug is fixed. If you are convinced the test itself is wrong, stop and ask.
- Make the smallest change that fixes the bug.
- In the report, the COMMIT subject is a fix, for example "fix(counter): count each event once (#12)".
