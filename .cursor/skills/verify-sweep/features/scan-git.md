# A Scan when git cannot answer

When git is missing, or a repository's `.git` entry cannot be read, the Scan keeps every path git could not answer about. Those paths are not Candidates. The table names them, the JSON lists them in `unanswered`, and the exit status is 1.

## Sub-features

- `missing-json` keeps every Answer key path and the tracked `node_modules` Trap, lists them in `unanswered`, and exits 1.
- `missing-table` prints `No Candidates.` and the git section, and exits 1.
- `unreadable-json` leaves a path beneath a `.git` git cannot read out of `candidates`, names it in `unanswered`, and still lists a sibling.
- `unreadable-table` prints the git section with that path, and the sibling row.
- `symlink-above` keeps `node_modules` out of the Candidates when the path reaches it through a symlink and the unreadable `.git` is above the real directory.
- `symlink-beside` lists `node_modules` when the unreadable `.git` sits above the symlink and not above the real directory.
- `nested-damaged` keeps `node_modules` out of the Candidates when its repository is damaged and sits inside a repository git can read.

## How to get to it (user POV)

- Run `sweep scan projects` with a `PATH` that has no git.
- Run `sweep scan --json` on a Project whose `.git/HEAD` is not a git `HEAD`.

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- `SWEEP_VERIFY_PATH` is the `PATH` of that one sweep process. The helper's own commands keep the caller's `PATH`.

- **Missing git, JSON.** Make a directory with no git in it. Run `mkdir -p "$RUN/scratch/no-git"`. Run `SWEEP_VERIFY_PATH="$RUN/scratch/no-git" "$H" run "$RUN" scan-git/missing-json -- scan --json projects`. Exit status `1`. stderr is empty. `candidates` is `[]`. `unreadable` is `[]`. Every Candidate in the Answer key is one `unanswered` entry whose `path` is `$RUN/fixture/<its path>` and whose `error` is `git could not answer`. `projects/tracked-app/node_modules` is one of those entries too. `git -C "$RUN/fixture/projects/tracked-app" --no-optional-locks ls-files` still prints paths under `node_modules/`.
- **Missing git, table.** Run `SWEEP_VERIFY_PATH="$RUN/scratch/no-git" "$H" run "$RUN" scan-git/missing-table -- scan projects`. Exit status `1`. stdout contains `No Candidates.` and `Git could not answer, so a path it might track is not a Candidate`, then `  $RUN/fixture/projects/tracked-app/node_modules`.
- **Unreadable git.** Build a scratch Project outside the Fixture.

```bash
S="$RUN/scratch/unreadable-git"
mkdir -p "$S/broken/node_modules" "$S/open/node_modules"
printf '{}\n' > "$S/broken/package.json"
printf 'x\n' > "$S/broken/node_modules/a.js"
printf '{}\n' > "$S/open/package.json"
printf 'x\n' > "$S/open/node_modules/b.js"
git -C "$S/broken" init -q -b main
printf 'garbage\n' > "$S/broken/.git/HEAD"
```

`git -C "$S/broken" ls-files` exits non-zero. Run `"$H" run "$RUN" scan-git/unreadable-json -C "$S" -- scan --json "$S"`. Exit status `1`. `candidates` has `$S/open/node_modules` and every Answer key Candidate whose path starts with `home/`, and not `$S/broken/node_modules`. `unanswered` has one entry, `$S/broken/node_modules`, with the error `git could not answer`.
- **Unreadable git, table.** Run `"$H" run "$RUN" scan-git/unreadable-table -C "$S" -- scan "$S"`. Exit status `1`. stdout has the row for `$S/open/node_modules`, the heading `Git could not answer, so a path it might track is not a Candidate`, and `  $S/broken/node_modules`.
- **Symlink ancestor.** Build two scratch trees. The symlink is not the last component of the Root, so the Root keeps that spelling.

```bash
L="$RUN/scratch/symlink-git"
mkdir -p "$L/real/proj/app/node_modules" "$L/else/app/node_modules" "$L/decoy"
printf '{}\n' > "$L/real/proj/app/package.json"
printf 'x\n' > "$L/real/proj/app/node_modules/a.js"
printf '{}\n' > "$L/else/app/package.json"
printf 'x\n' > "$L/else/app/node_modules/b.js"
git -C "$L/real" init -q -b main
printf 'garbage\n' > "$L/real/.git/HEAD"
git -C "$L/decoy" init -q -b main
printf 'garbage\n' > "$L/decoy/.git/HEAD"
ln -s "$L/real/proj" "$L/via"
ln -s "$L/else" "$L/decoy/jump"
```

`git -C "$L/real" ls-files` exits non-zero. Run `"$H" run "$RUN" scan-git/symlink-above -C "$L" -- scan --json "$L/via/app"`. Exit status `1`. `candidates` has every Answer key Candidate whose path starts with `home/` and not `$L/via/app/node_modules`. `unanswered` has that path, with the error `git could not answer`. Run `"$H" run "$RUN" scan-git/symlink-beside -C "$L" -- scan --json "$L/decoy/jump/app"`. Exit status `0`. `candidates` has `$L/decoy/jump/app/node_modules` and every Answer key Candidate whose path starts with `home/`. `unanswered` is `[]`.
- **Nested damaged repository.** `outer` is a repository git can read. `outer/sub` is a repository inside it, and its `.git/HEAD` is garbage. `outer/sub/node_modules` was tracked there.

```bash
N="$RUN/scratch/nested-git"
mkdir -p "$N/outer/sub/node_modules" "$N/outer/other/node_modules"
printf '{}\n' > "$N/outer/sub/package.json"
printf 'x\n' > "$N/outer/sub/node_modules/a.js"
printf 'r\n' > "$N/outer/readme"
printf '{}\n' > "$N/outer/other/package.json"
printf 'x\n' > "$N/outer/other/node_modules/b.js"
git -C "$N/outer" init -q -b main
git -C "$N/outer" add readme
git -C "$N/outer" -c user.email=fixture@example.invalid -c user.name=Fixture commit -qm r
git -C "$N/outer/sub" init -q -b main
git -C "$N/outer/sub" add node_modules package.json
git -C "$N/outer/sub" -c user.email=fixture@example.invalid -c user.name=Fixture commit -qm t
printf 'garbage\n' > "$N/outer/sub/.git/HEAD"
```

`git -C "$N/outer/sub/node_modules" rev-parse --show-toplevel` prints `$N/outer`. Run `"$H" run "$RUN" scan-git/nested-damaged -C "$N" -- scan --json --no-shared-caches "$N/outer"`. Exit status `1`. `candidates` has `$N/outer/other/node_modules` and not `$N/outer/sub/node_modules`. `unanswered` has `$N/outer/sub/node_modules`, with the error `git could not answer`.
- **Fixture unchanged.** Every step's `fixture-changes.txt` is empty.

## Gotchas

- An empty `PATH` has to be set only for the sweep process. Setting it for the helper hides `find` and `git`, and the doctor cannot run.
- Do not damage a `.git` inside the Fixture. The doctor compares that repository with `git ls-files`.
- The sibling Project has no `.git`. A Scan that keeps it too is keeping more than the unreadable repository.
