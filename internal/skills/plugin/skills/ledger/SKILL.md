---
name: ledger
description: Use when your partner runs /coop:ledger, /coop:ledger write or /coop:ledger close. Keeps a per-repo ledger of finished units of work so that a later, batched commit gets an accurate message, and marks the work store's cards done when their last entry closes. Never runs git write commands.
---

# Ledger

Your partner batches several small changes into one commit and works on
several threads at once in the same tree. The ledger records each
finished unit of work as it happens, so that when they finally commit,
the message is drafted from what actually got done rather than from
memory.

Arguments: `$ARGUMENTS`

- empty → **show**
- `write [free text]` → **write**
- `close [entry numbers]` → **close**

Anything else: say the three forms and stop.

## Files

Every change to the ledger goes through `coop work ledger`, and you never
edit its files yourself — not with Write, a shell redirect or `sed`.
Other sessions add entries concurrently; the command takes a lock that a
hand edit does not, and a hand-rolled close once truncated `open.md`. Run
each `coop work ledger …` call as its own Bash command — never inside
`$(…)`, never chained with `&&` — since coop lets it run without a prompt
only as a plain command.

- `coop work ledger add --files a.go,b.go [--slug <slug>] "<summary>"` —
  stamps the time, appends one entry and prints it.
- `coop work ledger ls` — the open entries, numbered from 1, oldest
  first. These numbers are what **close** takes.
- `coop work ledger close --subject "<subject>" <numbers>…` — moves those
  entries to `closed.md`, each followed by `↳ <subject>`, and removes
  them from `open.md`. It prints the lines it closed, then one
  `finished: <slug>` line per card that no entry still open carries. A
  bad number writes nothing.
- `coop work ledger` — prints the ledger directory, LEDGER below. The one
  file in it you write is `COMMIT_MSG`, the most recent drafted message,
  overwritten on every close.

An entry, as `ls` prints it after its number:

```
- YYYY-MM-DD HH:MM | path/one.ts, path/two.tsx | one-sentence summary | <slug>
```

Paths are repo-relative and are what **close** matches on, so list every
file the unit touched — not just the interesting ones. The fourth field
is the slug of the work-store card the entry belongs to, and it is
optional: a three-field line, ending after the summary, is a valid entry
everywhere in this skill. `/coop:sdd` and `/coop:tdd` add entries with
the same command.

## write

1. Work out what this session changed since its last ledger entry: the
   conversation is the primary source; `git status --porcelain` and
   `git diff --stat` confirm the file list. Do not include files this
   session did not touch, even if they are dirty — they belong to a
   parallel session.
2. If free text follows `write`, that is the summary verbatim. Otherwise
   write one sentence in the imperative, the way a commit body bullet
   reads: what changed and why, not how. It may not contain `|`.
3. Pass `--slug` when this session is working on a card — it was started
   from one, or created one (`/coop:brainstorm` does). Otherwise leave it
   off: a direct fix need not have a card.
4. If the work spans clearly separate concerns, add one entry per concern
   rather than one blob — close matches per entry.
5. Run `coop work ledger add` once per entry; it prints each back.

## close

1. Run `coop work ledger ls`. If it prints nothing, say the ledger is
   empty and stop.
2. Pick the entries being committed:
   - If entry numbers were given, use those (numbered as `ls` prints
     them).
   - Else run `git diff --cached --name-only`. If anything is staged,
     select every entry whose path list overlaps the staged set. Report
     any staged file that no entry covers and any selected entry with
     paths that are *not* staged — the first means undocumented work is
     going in, the second means the commit would describe work it does
     not contain. Ask whether to proceed, adjust, or stage more.
   - Else (nothing staged, no numbers) print **show** and ask which
     numbers to close.
3. Draft the commit message:
   - Subject: match the style of `git log -n 10 --format=%s` for this
     repo (case, punctuation, length). Summarise the selected entries;
     when they are unrelated, join short phrases with commas as the
     existing history does. Hard limit: 72 characters. If the summary
     won't fit, generalise it rather than truncating mid-phrase.
   - Blank line, then one bullet per selected entry, summary text only,
     grouped so related bullets sit together.
   - Nothing else: no attribution lines, no trailers, no file lists.
   - After writing it (step 4) and before printing it, check the subject
     length: `head -n 1 LEDGER/COMMIT_MSG | awk 'length > 72'` must
     print nothing. If it prints anything, shorten and rewrite the file.
4. Run `coop work ledger` for LEDGER, write the message to
   `LEDGER/COMMIT_MSG` and print it.
5. Close the entries. Run `coop work ledger ls` once more: new entries
   only ever join the end, but another session's close may have
   renumbered the list since step 1, so re-read the numbers of the
   entries you selected. Then run
   `coop work ledger close --subject "<subject>" <numbers>…` with the
   subject line from step 3. Check that the lines it printed are the
   entries you selected; if they are not, stop and show your partner
   both, since `closed.md` now holds the wrong ones. If it fails, it
   wrote nothing: report its error and stop.
6. Mark finished cards done. The `finished: <slug>` lines from step 5
   name the cards no entry still open carries — a run entry closing
   while a later review-fix entry for the same card stays open leaves
   that card in review, and it is not listed. Run
   `coop work ls --all --json` as its own command and drop any finished
   card it reports with stage `implementing`: its run is still in
   progress (or was abandoned) and only your partner can say which. Do
   not mark it done — name the card to your partner and say why.
   For the cards left, run one
   `coop work done <slug>... --reason "<subject>"` with all of them and
   the subject line as the reason. It asks your partner for permission;
   that is expected, since it hides the cards and unblocks whatever
   waits on them. No finished cards → skip this step.
   If `coop work done` fails, it wrote nothing: it checks every slug
   first and refuses the whole batch when one is unknown. Report the
   unknown slug(s) it named, run it again with only the valid ones, and
   carry on with the close. A card that never got marked is left out of
   step 7.
7. For each card marked done in step 6, run `coop work path <slug>` as
   its own command and use the directory it prints — never build the
   path yourself. Print the exact commands for your partner to run: one
   `git add <that directory>` per card, so the card's committed files
   (`task.md`, `spec.md`, `plan.md`, `done.md`) ride in the same commit
   — its `run/` ignores itself, so it is not staged — then the commit,
   with the `COMMIT_MSG` file in the LEDGER directory written out in
   full:

   ```
   git commit -F LEDGER/COMMIT_MSG
   ```

   Say that if they abandon the commit, those cards are left falsely
   done, just as the entries are left in `closed.md`; deleting a card's
   `done.md` reopens it.
8. Stop. Do not run `git commit`, `git add`, or any other git write
   command, and do not offer to.

## show

Run `coop work ledger ls` and print its entries as numbered, each with its
slug field when it has one. Where two or more entries share any path,
mention that they would close together under a staged commit. If it
prints nothing, say the ledger is empty.
