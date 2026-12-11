# A Size held elsewhere

When a file inside a Candidate has a hard link outside it, `sweep scan` says that this Size may be more than a Clean gets back. The table names that Candidate under `Held elsewhere, so this Size may be more than a Clean gets back`. The JSON sets `held_elsewhere` to true. When every hard link to those files is inside the Candidate, the section does not name it and `held_elsewhere` is false. The Size is still what `du -s` reports, with each hard-linked file counted once. A Scan changes nothing.

## Sub-features

- `outside` names `projects/web-app/node_modules`, whose license also has a name outside the Candidate.
- `inside` leaves `projects/stale-app/node_modules` out of that section. Both names of its note sit inside it.

## How to get to it (user POV)

- Run `sweep scan <Root>` on the Fixture's Root.
- Run `sweep scan --json <Root>` for the same Root.

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- `projects/web-app/node_modules/fake-alpha/LICENSE`, `projects/web-app/node_modules/fake-beta/LICENSE`, and `projects/web-app/elsewhere/LICENSE` are one file. `stat` reports 3 links, and 2 of those names are inside `projects/web-app/node_modules`. Linux and Git Bash use `stat -c %h` and `stat -c %d:%i`. macOS uses `stat -f %l` and `stat -f %d:%i`.
- `projects/stale-app/node_modules/fake-old/note.txt` and `note-again.txt` are one file. `stat` reports 2 links, and both names are inside that Candidate.

- **JSON.** Run `"$H" run "$RUN" scan-held-elsewhere/json -- scan --json projects`. Exit status `0`, stderr empty. `projects/web-app/node_modules` has `held_elsewhere` true. `projects/stale-app/node_modules` has `held_elsewhere` false. `$RUN/scratch/home/.cache/huggingface/hub/models--fake--one` and `models--fake--two` have `held_elsewhere` true. No other Candidate has `held_elsewhere` true. Each of those two `size` values equals `"$H" du "$RUN"` of that path.
- **Table.** Run `"$H" run "$RUN" scan-held-elsewhere/table -- scan projects`. Exit status `0`, stderr empty. stdout has one line `Held elsewhere, so this Size may be more than a Clean gets back`, then `  $RUN/fixture/projects/web-app/node_modules`, `  $RUN/scratch/home/.cache/huggingface/hub/models--fake--one` and `  $RUN/scratch/home/.cache/huggingface/hub/models--fake--two`. That section does not name `$RUN/fixture/projects/stale-app/node_modules`. The row for each Candidate is still present.
- **Unchanged.** Both steps' `fixture-changes.txt` are empty. `projects/web-app/elsewhere/LICENSE` is still there.

## Gotchas

- The third name is a hard link. A symlink would be a Link, and a Link is not another name of the file.
- The Size still counts the file once. A larger `size` than `du` means the hard link was counted twice, which is a different failure.
- The npm cache has its own hard-linked pair, and both names sit inside the cache, so `held_elsewhere` is false there. The two models share one blob, a hard link outside each model, so `held_elsewhere` is true for both.
