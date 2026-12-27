---
description: "Find the most direct way the code can do its job, prove it with a measurement, and make the change"
---

Target: $ARGUMENTS

If no target is given, use `git diff origin/dev...HEAD` plus the working tree, staged files and new files.

Make the code in scope do its job by the most direct route. You do every pass yourself: read without editing, check your findings, measure, then change. Do not call an external reviewer or subagent.

The usual failure is making something faster that should not happen at all, and calling it a win without a number.

## What efficient means

In this order. A gain lower in the list never pays for a loss higher up.

1. **Fewer steps and less code.** The work that does not happen is the cheapest.
2. **Fewer round trips.** Network calls, disk reads and writes, processes started, queries.
3. **Less CPU and memory**, where a measurement shows it matters.

## Scope

Use the files, folder or diff you were given. Otherwise use the change against `origin/dev`, plus the working tree, staged files and new files. Skip generated files, lockfiles and vendored code. List the scope before you start.

Read the `Optimize` section of `AGENTS.md` if there is one. It names the contracts, the benchmarks and the checks. If there is none, treat as a contract whatever a user or another program depends on, and look for benchmarks and checks yourself.

## 1. Fresh read

Read the scoped code from the top as if you had never seen it. Do not edit yet. For each entry point, follow one real call from start to finish and write down what it does: each call out, each pass over the data, each copy.

If a benchmark covers the code, or you can time an entry point, profile it once now. Reading says why something is slow. Only the profile says where the time goes.

Then ask of each piece of work, in this order. The first question that removes the cost is the answer; do not go further down for that piece.

1. **Does it need to happen?** Dead code, a value computed and dropped, an option nobody sets, a parameter every caller passes the same way, a layer that only passes its arguments on, two functions that do one job. Ask this of the requirement too: "the old code did it" is where it came from, not why.
2. **Does it need to happen again?** The same file read twice, the same value parsed or computed twice, a check the caller already made, setup repeated on every call.
3. **Does it need to do this much?** Everything loaded when one item is needed, a whole file held to read its first line, a second pass where one would do.
4. **Does it need to happen now?** Work on the path a person waits on that could happen after it, or only when its result is first asked for.
5. **Can it happen together?** A call inside a loop that one call could replace, steps awaited one after another that do not depend on each other.
6. **Can it be cheaper?** A loop inside a loop over the same data, a list searched where a set would be asked, a pattern compiled on every call, a process started where a function call would do, a copy made to change one field.

Look past the local trim. One change to how the code is arranged that makes a whole branch, mode or layer unnecessary is worth more than ten faster lines, so look for that change first.

Report each finding with its file and line, what is wasted, the direct route, which question found it, and how you would measure it.

## 2. Check the findings

- Reject a finding outside the scope, and one on a path that no caller reaches. An unreachable path is dead code: report it as that.
- Reject a finding you cannot trace. If you did not follow the call, you do not know what it costs.
- A change that removes code needs passing tests and nothing more.
- A change that adds code needs a number. If it cannot be measured, or the path runs once at startup, drop it.
- Work out the most a finding can save before you chase it. A step that takes a tenth of the time can save a tenth of it at most.
- Drop a change that makes the code harder to read for a gain nobody would notice.
- Order what is left by gain, largest first.

## 3. Measure before

For every finding that is not a plain removal, get a number before you touch the code. Use the repository's benchmark if it runs the path you are changing; a benchmark that never reaches it measures nothing. Otherwise use the smallest thing that counts the cost: calls made, allocations, bytes read, or time. Write the command and the number down.

A count needs one run. A time needs more care:

- Run each side at least five times and give the middle value and the range. A gap smaller than the spread between runs is no difference.
- Run both sides the same way: the same input, the same build, the same machine doing nothing else. Take turns between the sides when both can be built at once. When they cannot, run them back to back and say so.
- Check that the work happened and succeeded. A run that failed early, or whose result nothing read, is fast for the wrong reason.

Do not build a benchmark suite. A measurement you throw away after the report is fine.

## 4. Change

One finding, one measurement, keep or undo. Take the largest first, run the tests, measure again, and keep the change only if the number moved by more than the spread and the tests pass. Otherwise undo all of it. Never stack a second change on one you have not measured.

- **Delete first.** Removing the step beats making it faster.
- **Fix the cause.** If a caller asks for too much, change the caller. Do not cache what should not have been asked for twice.
- **Behavior may change when the gain needs it.** An internal function, an order of steps or an output nobody depends on is yours to change. Change the tests that pinned the old behavior, and name each one in the report.
- **Contracts do not change.** A contract is what a user or another program depends on: a public API, a command's output, a file or wire format, anything `AGENTS.md` lists. If the best route breaks one, stop on that finding and report the change you would make, who depends on the contract, and what it would gain.
- **Never weaken a test to pass.** A test changes only because the behavior it pins changed on purpose.
- **Add nothing that needs looking after** without a measured gain that pays for it: a cache, a pool, a worker, a dependency, a setting. A cache also needs a stated rule for when its entries go stale.
- **Bound what you make concurrent.** Say what the limit is and what happens when one of the calls fails.
- **Keep each change apart from the others**, as its own commit where you may commit, so one can be undone without the rest.
- **Fix the comments and docs the change makes wrong**, including any that state the old cost.

## 5. Read it again

When the list is done, read the changed code once more from the top and ask the six questions again. Removing one layer often shows that the next one was only there to serve it. Stop when a pass finds nothing worth its cost.

## 6. Verify and report

Run the checks the `Optimize` section of `AGENTS.md` names; if there is no section, run the checks in the repository's contributing guide, or the narrowest test and type or lint check for the files changed.

Report:

- Each change kept: what went, and either "removed code" or the number before and after with the command, the run count and the range. Call each one faster, no measurable difference, or inconclusive; only the first is a reason to have kept a change that added code.
- Each change tried and undone, in a line.
- Each behavior that changed, and each test changed to match.
- Each finding you dropped and why, in a line.
- Each contract change you would make but did not, with who depends on it and the expected gain.
- What you could not measure, and the checks you ran and did not run.
