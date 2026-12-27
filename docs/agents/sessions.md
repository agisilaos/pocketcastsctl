# Agent sessions

One chat owns one task in its own worktree and branch. Use GitHub Issues to
track work; a small task can start from the user's request.
Report findings before editing on a review or investigation unless implementation
is already authorized. Commit when asked; land when asked. Permission to commit
does not by itself authorize a push.

## Start

Check the report against current `origin/main` by behavior and symbol. Look
for an owner in `git worktree list`, active project threads, recent commits
and [GitHub issues](issue-tracker.md), including closed fixes. Match the
symptom and cause as well as the issue number. Link existing work instead of
starting a duplicate. Report any gaps in those checks.

Run `scripts/session start <name>` from an existing checkout. It fetches
`origin/main`, creates a sibling worktree on `fix/<name>`, and prints its path.
Use `i<number>-<topic>` for a tracked issue. Work at the printed path.
For a clean worktree already created by Codex,
reuse it with `git fetch origin main` and
`git switch --no-track -c fix/<name> origin/main`.

For a new chat, give it a brief it can act on without reading the old one:

> - **Task and issue:** the outcome and the issue link, if any.
> - **Checkout:** the worktree path and starting commit.
> - **Context:** decisions already made, evidence, and what is out of scope.
> - **Done when:** observable behavior and how to check it.
> - **Authorization:** investigate, implement, commit, or land as requested.

## Scheduled reviews

The daily regression, weekly deep, weekly consumer and monthly maintenance
reviews share ownership checks. Keep the parent review read-only. Group
symptoms with the same cause. Immediately before dispatch, recheck ownership
across reviews and reachable hosts. If ownership is unclear, flag the gap.

Open one named local Codex thread per actionable, unowned issue with the
brief above. Include the issue number when available. Link the thread from
the summary and distinguish dispatched work from verified fixes. Only the
issue thread starts its worktree and prepares the fix. If dispatch fails,
check for an existing thread before retrying.

## Work

Start with what the user tried and what happened. For a consumer review,
use the `cli-consumer-review` skill and record the first attempt through
public help and docs before consulting implementation or internal tests.

For a bug, make a focused regression test fail for the expected reason.
If a test is impractical, record a repeatable reproduction. Make the smallest
authorized change, rerun the same check and run the relevant
[nearby tests](../development.md#focused-checks). For a CLI change, run the actual
command and check stdout, stderr, exit status and the resulting state.
Check interactive behavior in a terminal. A preview proves only the preview.

Scheduled reviews use temporary state and fixtures. Keep them away from real
credentials, Keychain, browser profiles, queues and playback. Clearly separate
fixture evidence from live results. Save redacted evidence outside the checkout
in `~/Library/Logs/pocketcastsctl/threads/<name>/`.

### Long-running experiments

When elapsed time matters, keep the full run. Put timed actions and checkpoint
checks in the harness so a late agent response cannot shift a pause or stall.
For playback, follow the [fixture isolation guide](../../.agents/skills/pocketcasts-playback-verification/SKILL.md#isolate-the-run).

Start the harness once in a background task with completion notifications.
For a terminal tool that returns a session ID, use a short initial yield and
keep the ID with the command, revision and evidence path. Capture redacted
output and preserve the exit code. Continue independent work that will not
distort the measurement. Avoid sleeping in the chat until each checkpoint.

On completion, collect the original task’s exit status and verify every
expected checkpoint and final artifact. If notifications are unavailable,
recheck that same task when a decision depends on it. If the task disappears
without a final result, report the gap before considering a rerun.

## Review with Agis

For each proposed fix or design decision, link one self-contained local review
page. Show the problem, impact, recommended change, actual before and after
terminal output when available, checks, remaining gaps, branch and worktree.
For layout changes, show the terminal at the affected width. If a decision is
open, present the options and recommendation one decision at a time. Complete
all available checks before asking Agis for any human-only verification.

Scheduled reviews leave fixes uncommitted for individual approval. They do
not publish, change issues or land work. Keep reports brief when nothing
actionable was verified.

Before committing, inspect your diff for unrelated changes, check the docs it
affects, and stage explicit paths. Keep one logical change per commit.
Preserve other sessions' edits. Save a patch outside the checkout if you
need to set work aside, since Git stash is shared.

## Land

Once landing is authorized, fetch and rebase the committed work on the latest
`origin/main`. Review the committed range against the task and repository rules.
Get an independent review for CLI behavior and delivery tooling changes. Address
actionable findings and review again if the base or commit changes.

```sh
git fetch origin main
git rebase origin/main
base=$(git rev-parse origin/main)
reviewed=$(git rev-parse HEAD)
git log --oneline "$base..$reviewed"
git diff --check "$base..$reviewed"
# Review this exact range before running:
scripts/session land --base "$base" --reviewed "$reviewed"
```

`land` requires a clean session and the reviewed range. It takes a landing turn
shared by worktrees of this clone, checks that `main` is still the reviewed base,
and runs the same validation and race/benchmark targets as CI. The log and
stamped build go in a new evidence subdirectory. It then rechecks the checkout
and remote tip and pushes the exact SHA to `main` with a regular fast-forward
push. Use `--dry-run` to exercise the gate and push negotiation without updating
the remote.

If a check fails, read the log and fix it before trying again. If `main` moves,
fetch, rebase, and review the updated range. Separate clones do not share the
lock; Git also rejects a push that would discard remote commits. Verify that
`origin/main` contains the landed commit and check the GitHub CI run. Landing
does not publish a release.

### Monitor the pushed commit

After a real push, start one background check for the reviewed SHA. Continue
independent work while GitHub assigns a runner and executes the job.

```sh
scripts/session ci --reviewed "$reviewed" --background
```

The command prints the log path. Repeating it while the watcher is running
shares the same log. The watcher checks the push workflow on main every
30 seconds for up to an hour, records changes and requests a local macOS
notification on exit. When your agent supports background tasks with completion
notifications, you can run `--watch` in one such task instead. Avoid duplicate
watchers and foreground polling loops.

Before reporting CI success, check the latest attempt once with
`scripts/session ci --reviewed "$reviewed"`. Only a successful run exits 0.
Exit 2 means the run is pending or has yet to appear. A failed check or
unavailable result exits 1. Report pending or unavailable CI separately from
the push and link the run when available.

## Close

Debrief with the decisions, checks, open questions and next step. Include the
branch and path for unfinished work or the verified landed SHA for shipped work.
Put lasting workflow lessons in the docs and track deferred work in GitHub when
authorized. After checking the worktree is clean and its branch is on
`origin/main`, remove that worktree from the primary checkout with
`git worktree remove <path>`. Delete the local branch with `git branch -d` once
Git sees it as merged. Leave the session in place if it still holds work.
