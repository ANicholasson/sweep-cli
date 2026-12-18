# Scan as a table

`sweep scan` without `--json` prints, for a person, the configuration file it read or `none`, then the Roots it looked beneath, then the Candidates grouped by Project. Each group is the Project's path and a table with one row per Candidate giving its Size in human units, its Kind, its path, its Last used in UTC, a Stale mark and its Reason. A Candidate last used more than 30 days ago has `stale` in that column. The others leave it blank. A Scan that finds nothing prints `No Candidates.` instead of a table. One Docker data line follows, on its own. It changes nothing on disk.

## Sub-features

- `table-rows` lists every Candidate beneath the Root, grouped under its Project's path, with Size, Kind, path, Last used, a Stale mark and Reason.
- `table-roots` names each Root under a `Roots` heading before the table.
- `table-empty` prints `No Candidates.` when the Root holds none.
- `table-unchanged` leaves the Fixture exactly as it was.

## How to get to it (user POV)

- Run `sweep scan <Root...>` in a terminal.
- Run `sweep scan` with no Root inside a directory (see [Choosing Roots](./scan-roots.md) for the default Root).

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- `"$H" du "$RUN" "$RUN/fixture/projects/web-app/node_modules"` has given the Candidate's Size in bytes.

- **Rows.** Scan the Fixture's Root. Run `"$H" run "$RUN" scan-table/rows -- scan projects`. Exit status `0`, stderr empty. stdout starts with `Configuration`, then `  none`, then `Roots`, then `  $RUN/fixture/projects`, then the bun cache `$RUN/scratch/home/.bun/install/cache` and `added by sweep`, then the cargo registry `$RUN/scratch/home/.cargo/registry` and `added by sweep`, then the hub `$RUN/scratch/home/.cache/huggingface/hub` and `added by sweep`, then the npm cache path and `added by sweep`, then the pnpm store and `added by sweep`, then the yarn cache and `added by sweep`, a blank line, the Project path `$RUN/fixture/projects/recent-app` on its own line, and the header `SIZE  KIND  PATH  LAST USED  STALE  REASON` (columns padded by two or more spaces). One row has path `$RUN/fixture/projects/web-app/node_modules`, Kind `Dependencies`, and a Reason ending in `.`. The row for `$RUN/fixture/projects/rust-app/target` has Kind `Build output` and a Reason ending in `.`, and it is grouped under `$RUN/fixture/projects/rust-app`. The row for `$RUN/fixture/projects/stale-app/node_modules` contains ` stale `. The row for `$RUN/fixture/projects/recent-app/node_modules` does not. The rows for `$RUN/fixture/projects/work-app/kept` and `$RUN/fixture/projects/work-app/spare` have Kind `Worktree`, sit under one `(no Project)` heading, and do not contain ` stale `. There is no row for `$RUN/fixture/projects/work-app/dirty`, `$RUN/fixture/projects/work-app/loose` or `$RUN/fixture/projects/work-app/lost`. A later group is headed `Shared caches` and holds the bun cache, Kind `Cache`, the cargo registry, Kind `Cache`, both models, Kind `Models`, the npm cache, Kind `Cache`, the pnpm store, Kind `Cache`, and the yarn cache, Kind `Cache`. There is no row for `$RUN/fixture/projects/plain/target`, `$RUN/fixture/projects/plain/store`, `$RUN/fixture/projects/plain/.yarn/cache` or `$RUN/fixture/projects/plain/.bun/install/cache` or `$RUN/fixture/projects/plain/.cargo/registry`.
- **Size in the row.** Compare the row's Size with `du`. The row's value, such as `92.0 KiB`, is within 5% of one unit of the `du` bytes divided by 1024 (sizes under 1 KiB print as exact bytes, such as `512 B`).
- **Nothing outside the Root.** The table has no row under `$RUN/fixture/outside`.
- **Empty.** Scan a directory with no Candidate and Shared caches off. Run `"$H" run "$RUN" scan-table/empty -- scan --no-shared-caches projects/web-app/src`. Exit status `0`. stdout is `Configuration`, `none`, a blank line, `Roots`, the Root, a blank line, `No Candidates.`, a blank line, and one `Docker data` line. There is no `SIZE` header. Without the flag the npm cache is still listed; that is [Shared caches](./scan-shared-caches.md).
- **Held elsewhere.** stdout from `scan-table/rows` has one line `Held elsewhere, so this Size may be more than a Clean gets back`, then `  $RUN/fixture/projects/web-app/node_modules`, `  $RUN/scratch/home/.cache/huggingface/hub/models--fake--one` and `  $RUN/scratch/home/.cache/huggingface/hub/models--fake--two`. That section does not name `$RUN/fixture/projects/stale-app/node_modules`. The link counts are in [A Size held elsewhere](./scan-held-elsewhere.md).
- **Unchanged.** For both steps, `fixture-changes.txt` is empty and the helper printed `the Fixture is unchanged`.

## Gotchas

- The table has no row for `projects/tracked-app/node_modules`. That path is a Trap: git tracks files inside it. The ignored and untracked `node_modules` under `projects/tracked-app` are Candidates and do have rows.
- Rows come Root by Root, and within a directory in order of name; don't assert row positions across Roots.
- Human Sizes round to one decimal, so compare against `du` with the tolerance above, and use [Scan as JSON](./scan-json.md) for exact bytes.
- The `Not read, so the list may be short and a Size may be low` section appears only when something is unreadable; drive it through [A Scan that cannot read everything](./scan-unreadable.md).
- The Docker data line is not a Candidate row. Drive it through [Docker data](./scan-docker.md).
