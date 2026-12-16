---
name: sdd
description: Use when executing an implementation plan (e.g. one written with /coop:plan) for a card in coop's work store. Runs in the working tree against a declared file manifest, with a fresh implementer subagent per task and one whole-run review at the end. Takes the card slug as its argument. Never touches git.
---

# SDD (Streamlined Subagent-Driven Development)

Execute a plan in the working tree with a fresh implementer subagent per
task and a single broad review at the end. No worktree, no branches, no
commits, and no dependence on git state — the run tracks its own files.
The human does all real git, afterward.

**Core principle:** the run owns a declared set of files and snapshots
their before-state, so the final review sees exactly the run's work even
while your partner has unrelated changes in the same tree. Fresh context
per task, verified tests as the per-task gate, one whole-run review at
the end.

Your partner works on several things at once in this tree. Files outside
the manifest are someone else's work in progress. Treat them as
untouchable.

**Paths come from `coop work`, never from you.** Run each `coop work`
call as its own Bash command — never inside `$(…)`, never chained with
`&&` — and use the path it prints. coop lets those run without a prompt
only as plain commands. Two paths matter here:

- the **card directory**, printed by `coop work path <slug>`, which holds
  `plan.md`;
- **RUN**, printed by `coop work run <slug>`, which holds this run's
  state: `run.md`, `progress.md`, `base/` and `review.md`. It is
  self-ignoring, so nothing in it is ever committed.

Manifest paths are repo-relative; run the copy and diff commands below
from the repo root.

## Setup

1. `<slug>` = the card slug you were invoked with (`/coop:sdd <slug>`).
   With none, run `coop work ls`, show your partner the cards, and ask
   which one to run. Then run `coop work take <slug>`: it marks this
   session as working on the card, and changes nothing when this session
   already holds it. If it refuses because another session holds the
   card (`is running in <session>`) or its files (`overlaps`), stop and
   tell your partner rather than working beside it. If it says this
   session was not started by coop, say in a line that the card will not
   show as taken, and carry on. On any other refusal (the card is
   waiting, in review, parked or done, or this session is in another
   repo), tell your partner in a line what `take` said and ask whether to
   carry on; on a yes, carry on — the card just will not show as taken.
   The plan is `plan.md` in the directory
   `coop work path <slug>` prints. Then run `coop work run <slug>` once
   and remember the path it prints as RUN; it creates the directory and
   its `.gitignore`.
2. Read the plan once. Scan it for internal conflicts or anything a
   reviewer would flag as a defect that the plan explicitly mandates.
   A plan written with `/coop:plan` declares `**Files:**` and
   `**Covering tests:**` for every task; those are the task's file set
   and gate. For a hand-written plan that does not, fall back: during the
   same scan, for each task with no file list or covering test command,
   infer them. Raise everything found — defects AND inferred file sets
   AND inferred test commands — as ONE batched question to your human
   partner before task 1. A file set your partner confirms counts as
   declared.
3. Build the **manifest**: the union of every task's file set. Run
   `coop work claims`: it lists every other run that holds a claim — its
   slug, its date, and its manifest paths. Ignore this slug's own entry.
   If a claim overlaps your manifest, STOP: name the slug, the
   overlapping paths, and that run's date, and ask your partner whether
   it is still active. A finished run deletes its own run.md, so a
   surviving claim is either live or abandoned and only your partner can
   tell you which. Never clear another run's claim on your own judgement.
4. Write `RUN/run.md` once, with a single Write, never edited afterward:
   the plan path, the date, and a `## Manifest` section listing one path
   per line. That heading is what makes the file a claim other runs can
   see.
5. Snapshot the before-state — `mkdir -p RUN/base`, then one
   `cp --parents <every manifest file that exists> RUN/base/`.
   A manifest file that does not exist yet gets no snapshot; that absence
   is how "created by this run" is represented. Never read files into
   context just to copy them.
6. Create `RUN/progress.md` with one line per plan task, numbered to
   match the plan: `- [ ] N. <title>`. Update it as the run advances
   (see Per task): mark in progress when dispatching, completed when
   done. This file is the source of truth for progress and survives
   compaction and even a killed session — on any resume, it is your
   recovery map. It is the progress record regardless of which task
   tools the harness offers.
7. Smoke-check the covering test commands now — the DISTINCT commands,
   deduped across tasks, not one run per task. The smoke proves the
   command resolves and collects tests, not that it is green: use the
   runner's list/collect-only mode when it has one (e.g. `vitest list`)
   and fall back to a real run only when it doesn't. Gates run in
   the real tree, so containerized and host tooling both work with no
   mounts, symlinks, or path translation. A gate that cannot run at all
   is a plan defect — raise it in step 2's batched question.

**Resume.** If `RUN/run.md` already exists *with a `## Manifest`
section*, a prior run of this plan did not finish. Ask your partner
whether to resume or discard. A `RUN/review.md` with **no** run.md is a
*finished* prior run of this same plan, kept for your partner's review —
say so, and empty RUN (everything but its `.gitignore`) before starting
fresh so its stale `base/` can't be mistaken for this run's baseline.
Resuming: read `RUN/progress.md` for what finished; use the plan plus
the current tree only to judge tasks it shows as in progress. Do NOT
re-snapshot `base/` — it is the run's original baseline and is still
correct. Discarding: empty RUN the same way and start over. Touch only
this slug's RUN; other cards' runs may be concurrent.

## Per task

**No subagent tool?** Do each task yourself, in plan order, under the same rules and gates, and do the final review yourself after re-reading the plan and the spec. Say in your closing report that no fresh reviewer read it.

1. Dispatch a fresh implementer subagent with:
   - one line on where this task fits in the project
   - the plan path and task number: "read task N — it is your requirements"
   - interfaces/decisions from earlier tasks the plan cannot know
   - `Files:` the exact paths this task may touch
   - `Covering tests:` the exact command that gates this task
   - these hard rules: **touch only your declared files. If the task
     turns out to need any other file, stop and return NEEDS_CONTEXT
     rather than editing it — every other file in this tree belongs to
     unrelated work in progress. No git write commands, ever (no
     add/commit/stash/checkout/reset), no worktrees, no branch changes.
     Do not invoke /coop:tdd and do not write ledger entries — the run
     writes one entry at Finishing.** Edit files in place.
   - the contract: return only STATUS (DONE / DONE_WITH_CONCERNS /
     NEEDS_CONTEXT / BLOCKED), the files touched, and a one-line test
     summary.
2. Use the cheapest model that fits: complete spec touching 1-2 files →
   cheap tier; multi-file integration → mid tier; judgment/design →
   capable tier. Always name the model in the dispatch.
3. On DONE, in this order:
   - **Manifest check.** Compare the returned files-touched against the
     declared set. A file outside it has no `base/` snapshot, so the
     final review would silently omit that change. Stop, report exactly
     which file, and ask before continuing.
   - **Gate check.** Re-run the covering test command yourself — cheap
     Bash, not a subagent. Self-reported green is not the gate; green you
     observed is. A failure goes back to the implementer.
   - Mark the task completed in `progress.md`, noting files touched and
     any concerns on its line. Do NOT dispatch a reviewer.
4. On NEEDS_CONTEXT / BLOCKED: supply context or escalate per the plan;
   never let a stuck implementer retry unchanged. On DONE_WITH_CONCERNS:
   read the concerns, fix correctness/scope issues before moving on, and
   record observations on the task's `progress.md` line.

## Parallel waves

Tasks may run concurrently ONLY when the plan proves they can't collide.
When it can't prove it, serialize — that is always correct.

- Group tasks into waves using the plan's per-task file lists and
  Interfaces blocks: a wave is tasks with (a) no dependency on each
  other's outputs and (b) pairwise-disjoint declared file sets
  (partner-confirmed sets from Setup step 2 count as declared). A task
  with no declared or confirmed file set runs alone. Cap waves at 6.
- Tasks that touch shared artifacts — lockfiles, dependency manifests,
  generated code, repo-wide formatting or renames — always run alone.
- Dispatch a wave's implementers in one message (parallel tool calls).
- Wave implementers do NOT run tests — add that to their dispatch: they
  implement, then report files touched. The observed-green gate for the
  whole wave is yours: after ALL members return, run the manifest check
  on each, then run the union of their covering tests yourself — as ONE
  runner invocation where the runner takes multiple targets (one vitest
  command with several file args beats N cold starts), serially only
  where commands can't merge. Only then mark the wave's tasks completed
  in `progress.md`.
- If two wave members report the same file, treat the wave as suspect: if
  the combined tests pass, note it for the final reviewer; if they fail,
  redo those tasks serially from the current tree state.

## Final review (once, after all tasks)

1. Build the review package into `RUN/review.md`. This is the whole
   reason `base/` exists, and it is what keeps the review correct
   despite unrelated changes in the tree:
   - each manifest file with a snapshot:
     `diff -u RUN/base/<path> <path>`
   - each manifest file without one (created by this run): its full
     current contents
   - skip binaries
   Never use `git diff` for this — it folds in your partner's concurrent
   work and buries the run's changes in it.
2. Dispatch one reviewer subagent on a capable model, read-only, with the
   review package, the plan path, and the concerns collected in
   `progress.md`. It reports findings with file:line evidence,
   severity-rated.
3. Dispatch ONE fix subagent with the complete Critical/Important
   findings list — not one per finding. It is bound by the same manifest
   and re-runs the covering tests. Re-review only if the fixes were
   substantial.

## Finishing

1. There is no landing step. The edits have been in the working tree
   since task 1, and every gate already ran against the real tree.
2. Delete `RUN/run.md` and nothing else. That releases the manifest so
   another run may claim those files, and moves the card to review.
   `base/`, `review.md` and `progress.md` stay on disk deliberately: your
   partner reviews and commits after you stop, and those are what let
   them re-read exactly what the run changed without untangling it from
   their concurrent work.
3. Record the run in the ledger, so it reaches `/coop:ledger close` and
   the commit message, with exactly one command, run as its own Bash
   command:

   ```
   coop work ledger add --files <every manifest path, comma-separated> --slug <slug> "<one-sentence summary>"
   ```

   The summary is imperative, the way a commit body bullet reads: what
   changed and why, not how; it may not contain `|`. The command stamps
   the time and prints the entry. Never edit the ledger's files yourself.
4. Collect what is left over — each review finding you deliberately did
   not fix and each concern in `progress.md` left open — and triage it
   yourself before your partner sees it. Merge duplicates, and drop
   outright anything that is taste, speculation, or already covered by
   an open card (`coop work ls`). Then group what is left by what would
   be picked up together — the same files, the same subsystem or one
   root cause, fixed in one sitting — so a candidate is a piece of
   work, not a finding: every card costs a session of its own, and five
   one-line cards cost five. Related is not enough: a group your
   partner would want to park or finish half of is two candidates. A
   finding that belongs with a card `coop work ls` shows as `inbox` is
   a candidate to join that card, not to become its sibling. **File
   nothing yet**: a card is work your partner will later pick up cold,
   so they choose which of these become one. Write the candidates under
   a `## Follow-up candidates` heading at the end of `RUN/progress.md`,
   as a numbered list (never checkboxes), so they outlive this session
   if the question below goes unanswered. Each item: the work in a
   line; under it each finding — what is wrong, with file:line, and
   what it costs if left; and your recommendation, `card`,
   `note <slug>` (join that inbox card) or `skip`, with the reason in a
   few words.
5. Report to your human partner: the manifest, so they know exactly which
   paths this run touched; what changed; what the review found and
   fixed; and test status. **Never commit — they handle git
   themselves.** With no candidates, say so and go to step 7.
6. Otherwise end the report with the numbered candidates and your
   recommendation on each, and ask which to file: numbers, `all`,
   `none`, or "as recommended". Then wait — do not mark the session
   finished while the question is open, because it is not. On the
   answer, file each chosen candidate, every command on its own and on
   one line. A new card is
   `coop work add "<the work, in a line>" --title "<short title>" --from <slug>`,
   which prints its slug — the short title is a few words a person would
   recognise the card by, at most 50 characters — then one
   `coop work note <new-slug> "<finding, with file:line>"` per finding,
   so the card's title is the work and its body the findings. One
   joining an existing card is just the
   `coop work note <inbox-slug> "<finding, with file:line>"` lines.
   `note` refuses a card past inbox; file that candidate as a card
   instead. Reword any your partner corrected, and tell them the slugs
   filed or added to. A candidate they turn down is dropped, not filed
   for later.
7. Mark this session finished, with one command run on its own:
   `coop work finished`. It tells coop's session list there is nothing
   left to do here; it touches nothing in the store, and your partner
   typing into the session again clears it. Stop.

Abandoning a run is your partner's call and their command — the manifest
in your report is what tells them which paths to revert. Do not offer to
revert files yourself.

## Red flags

- Creating a worktree, a branch, or a commit → none of those belong here.
- ANY git write command → your partner does all git. Read-only git isn't
  needed either; the run's state is the manifest and `base/`.
- Using `git diff` to build the review package → it includes unrelated
  work in progress. Diff against `base/`.
- Editing a file outside the manifest → it has no baseline, so the review
  will silently miss the change, and it is probably someone else's work.
  Stop and ask.
- Re-snapshotting `base/` mid-run → it is the run's original baseline.
- Reading files into context just to copy them → `cp --parents`.
- Building a card or run path yourself, or calling `coop work` inside
  `$(…)` or an `&&` chain → run it on its own and use what it prints.
- Dispatching a per-task reviewer → one review, at the end.
- Running `coop work add` or `coop work note` before your partner has
  picked from the follow-up candidates → every card costs them a triage
  later; ask first.
- One candidate per review finding → findings fixed in one sitting are
  one card.
- Running the same covering command twice back-to-back with no edits in
  between (per-member wave runs, smoke + first gate on the same command)
  → one observed green is the gate; the second run buys nothing.
- Long && chains with variables and backup/restore logic → they defeat
  the permission sandbox's analysis and your partner's ability to review
  the prompt. Prefer several small plain commands.
- Parallel implementers outside a declared wave, or a wave whose file
  sets you didn't verify as disjoint → serialize; "probably independent"
  is not a wave.
- Pasting whole plans or diffs into dispatch prompts → hand paths instead.
