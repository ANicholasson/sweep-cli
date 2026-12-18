# Scan as JSON

`sweep scan --json` prints the same Scan as one JSON document for scripts: `version` 1, the `configuration` file or `""`, the `roots`, the `candidates` with exact Size in bytes, each Candidate's Project path, Last used and Stale mark, whether a Size is held elsewhere, the paths that were `unreadable`, and the paths in `unanswered` that git could not answer about. Every list is `[]` when empty, never `null`. A Size equals what `du -s` reports for the path, each hard-linked file counted once. `project` is the directory of the manifest beside the Candidate. `last_used` is UTC. `stale` is true when that time is more than 30 days before the Scan. `held_elsewhere` is true when a file inside the Candidate has a hard link outside it, and false when every hard link to those files is inside.

## Sub-features

- `json-shape` prints one document with `version`, `roots`, `candidates`, `unreadable` and `unanswered`, and each Candidate has `path`, `size`, `kind`, `ecosystem`, `reason`, `project`, `last_used`, `stale` and `held_elsewhere`.
- `json-key` lists every Candidate in the Answer key exactly once, with the Answer key's Kind.
- `json-size` gives each Candidate's Size as the exact bytes `du -s` gives, with a hard-linked file counted once.
- `json-empty` writes `"candidates": []`, `"unreadable": []` and `"unanswered": []` when there are none.
- `json-unchanged` leaves the Fixture exactly as it was.

## How to get to it (user POV)

- Run `sweep scan --json <Root...>`.
- Run `sweep scan <Root...> --json`: the flag may come after the Roots (see [Choosing Roots](./scan-roots.md)).

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- `$RUN/evidence/answer-key.json` is read for the Candidates and Kinds expected.

- **Match.** Scan the Fixture's Root. Run `"$H" run "$RUN" scan-json/match -- scan --json projects`. Exit status `0`, stderr empty, stdout one JSON document with `"version": 1`. `roots` is `$RUN/fixture/projects`, then the bun cache `$RUN/scratch/home/.bun/install/cache`, then the cargo registry `$RUN/scratch/home/.cargo/registry`, then the hub `$RUN/scratch/home/.cache/huggingface/hub`, then the npm cache path, then the pnpm store, then the yarn cache. `added` is the bun cache, then the cargo registry, then the hub, then the npm cache, then the pnpm store, then the yarn cache.
- **Answer key.** For each Candidate in the Answer key, exactly one entry in `candidates` has `path` equal to `$RUN/fixture/<its path>` and `kind` equal to its Kind. With jq: `jq -r '.candidates[] | "\(.path) \(.kind)"' "$RUN/evidence/scan-json/match/stdout"`. Each entry has a non-empty `ecosystem` (`Node` for a `node_modules` Candidate and for the npm cache, `pnpm` for the pnpm store, `yarn` for a `.yarn/cache` Candidate and for the yarn cache, `bun` for the bun cache, `Cargo` for the cargo registry and for `projects/rust-app/target`, `Git` for `projects/work-app/kept` and `projects/work-app/spare`) and a `reason` ending in `.`. `project` is the directory of that path for a Candidate beneath the user's Root, and `""` for the npm cache, the pnpm store, the yarn cache, the bun cache, the cargo registry and a Worktree. For `.yarn/cache`, `project` is the directory that holds `package.json`. `stale` is true for `projects/stale-app/node_modules`, for `projects/stale-app/.yarn/cache`, for the npm cache, for the pnpm store, for the yarn cache, for the bun cache and for the cargo registry, and false for `projects/recent-app/node_modules` and for `projects/recent-app/.yarn/cache`, `projects/work-app/kept` and `projects/work-app/spare`. The `kind` of `projects/rust-app/target` is `Build output`. No `path` is `$RUN/fixture/projects/plain/target`, `$RUN/fixture/projects/plain/store`, `$RUN/fixture/projects/plain/.yarn/cache`, the yarn lookalike under `projects/plain`, `$RUN/fixture/projects/plain/.bun/install/cache`, `$RUN/fixture/projects/plain/.cargo/registry`, `$RUN/scratch/home/.yarn/berry/cache`, or a `.yarn/releases`, `.yarn/plugins` or `.yarn/unplugged` directory.
- **Size.** Measure independently. Run `"$H" du "$RUN" "$RUN/fixture/projects/web-app/node_modules"`. The `size` of that Candidate equals the bytes `du` printed, exactly.
- **Hard link counted once.** `projects/web-app/node_modules/fake-alpha/LICENSE` and `fake-beta/LICENSE` are one file (about 64 KiB) under two names inside the Candidate, and `projects/web-app/elsewhere/LICENSE` is a third name of that file outside it. The exact match with `du`, which counts the file once, is the proof; a Size about 64 KiB above `du` means it was counted twice. `held_elsewhere` is true for that Candidate and for both models, which share a blob. It is false for every other Candidate, whose hard-linked names all sit inside.
- **Held elsewhere.** `jq -r '.candidates[] | select(.held_elsewhere) | .path' "$RUN/evidence/scan-json/match/stdout"` prints `$RUN/fixture/projects/web-app/node_modules`, `$RUN/scratch/home/.cache/huggingface/hub/models--fake--one` and `$RUN/scratch/home/.cache/huggingface/hub/models--fake--two`.
- **Empty lists.** Scan a directory with no Candidate and Shared caches off. Run `"$H" run "$RUN" scan-json/empty -- scan --json --no-shared-caches projects/web-app/src`. Exit status `0`, and stdout contains `"candidates": []`, `"added": []`, `"unreadable": []` and `"unanswered": []`, not `null`.
- **Git rule.** No `path` is `$RUN/fixture/projects/tracked-app/node_modules`. `git -C "$RUN/fixture/projects/tracked-app" --no-optional-locks ls-files` prints paths under `node_modules/`. The ignored and untracked Candidates from the Answer key are listed. `projects/work-app/kept` and `projects/work-app/spare` are listed, and `git -C` of each with `--no-optional-locks ls-files` prints its tracked files. No `path` is `projects/work-app`, `projects/work-app/dirty`, `projects/work-app/loose` or `projects/work-app/lost`. `unanswered` is `[]`.
- **Unchanged.** For every step, `fixture-changes.txt` is empty.

## Gotchas

- The tracked `node_modules` Trap is absent. Counting it as a Candidate fails the step. The Answer key's Candidate list is what a Scan must find.
- Measure with `"$H" du`, not a bare `du -sk` or `du -sb`: the helper asks for 512-byte blocks the way the end-to-end test does, and `-b` gives apparent size, which is not a Size.
- Measure after the Scan, never before launch: the file system may still be placing new blocks right after the Fixture is built. If `du` and `size` disagree, measure again; two equal `du` readings settle it.
- Paths in the JSON are absolute and include the run directory; replace it with `$RUN` before pasting into a pull request.
- `dockerData` is Docker data, not a Candidate. Drive it through [Docker data](./scan-docker.md).
