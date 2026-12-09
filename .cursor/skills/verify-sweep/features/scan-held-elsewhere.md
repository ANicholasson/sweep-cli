# A Size held elsewhere

When a file inside a Candidate has a hard link outside it, `sweep scan` says that this Size may be more than a Clean gets back. The table names that Candidate under `Held elsewhere, so this Size may be more than a Clean gets back`. The JSON sets `held_elsewhere` to true. When every hard link to those files is inside the Candidate, the section is absent and `held_elsewhere` is false. The Size is still what `du -s` reports, with each hard-linked file counted once. A Scan changes nothing.

## Sub-features

- `outside` names the Candidate whose file also has a name outside it, in the table and in `held_elsewhere`.
- `inside` leaves that section out for a Candidate whose hard-linked names are all inside it, and sets `held_elsewhere` to false.

## How to get to it (user POV)

- Run `sweep scan <Root>` on a Project whose Candidate holds a file that is also linked outside that Candidate.
- Run `sweep scan --json <Root>` for the same tree.

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- The Fixture has no hard link that leaves a Candidate, so build a scratch tree in `$RUN/scratch/held`:

```bash
S="$RUN/scratch/held"
mkdir -p "$S/shared/node_modules/pkg" "$S/shared/keep" "$S/inner/node_modules/pkg"
printf '{}\n' > "$S/shared/package.json"
printf '{}\n' > "$S/inner/package.json"
printf 'shared\n' > "$S/shared/keep/body.txt"
ln "$S/shared/keep/body.txt" "$S/shared/node_modules/pkg/body.txt"
printf 'inner\n' > "$S/inner/node_modules/pkg/body.txt"
ln "$S/inner/node_modules/pkg/body.txt" "$S/inner/node_modules/pkg/body-again.txt"
```

`stat` reports more links for `$S/shared/node_modules/pkg/body.txt` than the number of regular files inside `$S/shared/node_modules` that are that same file. For `$S/inner/node_modules/pkg/body.txt` those two numbers are equal and at least 2. Linux and Git Bash use `stat -c %h` and `stat -c %d:%i`. macOS uses `stat -f %l` and `stat -f %d:%i`.

- **Both.** Run `"$H" run "$RUN" scan-held-elsewhere/both -- scan --json --no-shared-caches "$S"`. Exit status `0`, stderr empty. `candidates` has `$S/inner/node_modules` with `held_elsewhere` false and `$S/shared/node_modules` with `held_elsewhere` true, and no other Candidate. Each `size` equals `"$H" du "$RUN"` of that path.
- **Table.** Run `"$H" run "$RUN" scan-held-elsewhere/table -- scan --no-shared-caches "$S"`. Exit status `0`, stderr empty. stdout has one line `Held elsewhere, so this Size may be more than a Clean gets back`, then `  $S/shared/node_modules`. That section does not name `$S/inner/node_modules`. The row for each Candidate is still present, and its Size is within 5% of one unit of the `du` bytes, as in [Scan as a table](./scan-table.md).
- **Unchanged.** Both steps' `fixture-changes.txt` are empty. The scratch tree's files are still there, including both names of each hard-linked file.

## Gotchas

- `ln` without `-s` is the hard link. A symlink is a Link, and a Link is not a second name of the file.
- `--no-shared-caches` keeps the npm cache out of this Scan. The cache in the Fixture's home has its own hard-linked pair, and that pair sits inside the cache.
- The Size still counts the file once. A larger `size` than `du` means the hard link was counted twice, which is a different failure.
