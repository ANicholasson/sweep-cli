# sweep verification map

This directory is the maintained source for verifying what a user of `sweep` sees. Read this index, then use the matching feature file as the recipe. Use `GLOSSARY.md` terms throughout.

## Baseline preconditions

- `H` is the helper, `.cursor/skills/verify-sweep/scripts/sweep-verify`, and `RUN` is the directory `"$H" launch` printed, from the checkout under test.
- `"$H" doctor "$RUN"` ends with `doctor: worth driving`.
- The Fixture at `$RUN/fixture` is as the fixture tool built it. Its Answer key (`$RUN/evidence/answer-key.json`, version 1) names the Root, every Candidate with its path and Kind, and every Trap with its reason. `shared_caches` lists the Shared cache Roots the Fixture builds, in the order a Scan prints them, as paths relative to the Fixture. Launch writes those Roots as absolute paths, one per line, in `$RUN/evidence/shared-caches.txt`. A line is that Root under `$RUN/scratch/home`, which is where a Scan reports it. A Candidate whose Answer key path starts with `home/` is reported the same way: `$RUN/scratch/home` plus the rest of the path. Any other Candidate is `$RUN/fixture/` plus its Answer key path. The helper points `HOME` and `USERPROFILE` at `$RUN/scratch/home`, a copy of the Fixture's home, unless the caller already pointed that variable at a path inside the run. A Scan adds every Root in `$RUN/evidence/shared-caches.txt` unless the step passes `--no-shared-caches` or the file sets `shared_caches` off. `stale-app` was last used 60 days before the Fixture was built, and `recent-app` one day before. The files inside each Shared cache Root are 60 days old. A Shared cache stays out of the default Pick. `shifted-app` was last used when the Fixture was built. A linked worktree is a Candidate only when the Answer key lists it. The repository's main worktree is not a Candidate. Two model Candidates share one blob, and each also holds a hard link of that blob inside itself.
- Never drive a run that this verification did not launch.

## Driving conventions

- Every step is `"$H" run "$RUN" <feature-id>/<step> [-C <dir>] -- <sweep args>`. The working directory defaults to `$RUN/fixture`, so Roots below are relative to it.
- Treat each command as literal: keep flags, order and `--` exactly as written.
- Take every expected value from the Answer key, `$RUN/evidence/shared-caches.txt`, `"$H" du`, `git ls-files` or the listing, never from another sweep output.
- State that a recipe needs beyond the Fixture is built in `$RUN/scratch/`, never in the Fixture.
- Inspect the Trap's repository only with `git --no-optional-locks`. A plain `git status` there rewrites `.git/index`, which changes the Fixture and fails the doctor.

## Proof and skip reporting

- Each step's evidence is `$RUN/evidence/<feature-id>/<step>/`: `command.txt`, `stdout`, `stderr`, `status`, `fixture-changes.txt`.
- Every Scan step needs an empty `fixture-changes.txt`. A non-empty one fails the step, whatever the output says.
- Report an unreachable step with its command and the unmet precondition. Do not count it as verified through another entry point.
- Run `"$H" doctor "$RUN"` once more after the last step, then `"$H" cleanup "$RUN"`.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behaviour, then exactly four H2 sections in this order:

1. `Sub-features`: short IDs, one line each.
2. `How to get to it (user POV)`: every user entry point.
3. `Driving it with sweep-verify`: starts with `Preconditions:`, then labelled bullets pairing each action with an exact command and the observable result.
4. `Gotchas`: traps that can waste or invalidate a run.

Keep implementation details out of the map. Name only user paths, commands, required state and observable proof.

## Features

- [Scan as a table](./scan-table.md) covers the Roots header, Candidates grouped by Project, one row per Candidate with Size, Kind, path, Last used, the Stale mark and Reason, and `No Candidates.`.
- [Docker data](./scan-docker.md) covers the one reported-only line, the `dockerData` field, and a Scan that still exits zero when Docker is missing or not running.
- [Scan as JSON](./scan-json.md) covers the version 1 document, exact Sizes against `du`, the Answer key's Candidates, each Candidate's Project, Last used and Stale mark, and empty lists.
- [A Size held elsewhere](./scan-held-elsewhere.md) covers a Candidate whose file has a hard link outside it, and a Candidate whose hard links all sit inside it.
- [Choosing Roots](./scan-roots.md) covers the default Root, several and overlapping Roots, flags after Roots, `--`, the Root rule Trap, and bad Roots that stop the Scan.
- [A Scan that cannot read everything](./scan-unreadable.md) covers exit status 1 and the unreadable list in both formats.
- [A Scan when git cannot answer](./scan-git.md) covers a missing git and a repository git cannot read. The table and the JSON say so, the exit status is 1, and a path beneath that repository is not a Candidate.
- [A Scan of a tree built to mislead it](./scan-hostile.md) covers Links beneath a Root, a Root that is a Link, an unreadable directory inside a Project, a repository nested in a Candidate, and a `docker` that never answers.
- [Version and usage](./version-and-usage.md) covers `--version`, plain `sweep` with no interactive terminal, the usage message, and unknown commands and flags.
- [Interactive screen](./screen.md) covers the list plain `sweep` opens on a terminal: the default Pick, Shared caches, Docker data, the Reason, the running total, the keys, the review, confirming the same Clean as the command line, and quitting without a change.
- [Dry run writes a Plan](./clean-dry-run.md) covers the default Pick, the Plan file in the per-user cache, `--pick`, a Plan path inside a Candidate, a Plan path inside a Project, and the Configuration a dry run reads: Roots, the Stale threshold, the Ignore list and the file it names.
- [Pick by Kind, Ecosystem and age](./clean-pick.md) covers narrowing a dry run by Kind and Ecosystem, changing the age that counts as Stale for one run, picking every Candidate whatever its age, and leaving Shared caches and Docker data unpicked.
- [Clean carries out a Plan](./clean.md) covers moving the Plan's Candidates to the trash on Linux, macOS and Windows, a Skip under each Safety rule, a Candidate the trash cannot take, a Plan that is refused, and an Ignore path in force when the Clean runs.
- [Delete on request](./clean-delete.md) covers one Clean that deletes the Plan's Candidates permanently, the Safety rules re-checked before each Delete, and a dry run that refuses the flag.
- [Configuration](./scan-configuration.md) covers the per-user file: default Roots, the Stale threshold, the Ignore list, the shared-caches setting, and a missing or rejected file.
- [Shared caches](./scan-shared-caches.md) covers the Roots sweep adds, the Shared caches group, a split cache's entries, `--no-shared-caches`, and a Pick that leaves them out unless `--pick-caches` names the Ecosystem or `--pick` names one Candidate.

A Clean is driven only against `$RUN/fixture`. Proof that a Clean moved Candidates is the listing showing them in the Fixture's trash, with every Trap still present. Proof that a Clean deleted Candidates is the listing showing them gone from the tree and absent from that trash, with every Trap still present.
