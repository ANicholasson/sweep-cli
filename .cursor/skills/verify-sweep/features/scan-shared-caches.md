# Shared caches

A Scan adds each known Shared cache as a Root inside the home directory, without being pointed at it. The npm cache is one Candidate of Kind Cache. The pnpm store is one Candidate of Kind Cache, the whole directory, at the documented default path. A directory that only looks like the store is not a Candidate. The Hugging Face hub is split: only a directory named `models--*` directly inside it is a Candidate of Kind Models. The hub directory is not a Candidate, and neither is any other entry there. All of these are listed under `Shared caches`, apart from the Candidates beneath the Roots the user gave. Each Root is marked `added by sweep` and written in the Plan. None of them is in the default Pick. `--no-shared-caches` and `shared_caches = false` leave them out. `--pick-caches Node` picks the npm cache for one run and leaves the pnpm store out. `--pick-caches pnpm` picks the store and leaves the npm cache. `--pick` of one model picks that model and leaves the other.

## Sub-features

- `cache-found` lists the npm cache, marked as a Root sweep added, in the Shared caches group.
- `cache-off` leaves it out with `--no-shared-caches`, and the Roots are only the ones the user gave.
- `cache-setting` leaves it out when `shared_caches` is false.
- `cache-pick` leaves it out of the default Pick and adds it with `--pick-caches`.
- `store-found` lists the pnpm store, Kind Cache, Ecosystem pnpm, and not a directory that only looks like the store.
- `store-pick` leaves the store out of the default Pick, adds it with `--pick-caches pnpm`, and leaves it out of `--pick-caches Node`.
- `models-found` lists each model, Kind Models, and not the hub directory.
- `models-pick` leaves both models out of the default Pick.
- `models-clean` deletes one model and leaves the other, including the blob both held.

## How to get to it (user POV)

- Run `sweep scan` anywhere. The npm cache is listed when it exists in the home directory.
- Run `sweep scan --no-shared-caches` to look only beneath the Roots you gave.
- Set `shared_caches = false` in the configuration file to leave Shared caches off.
- Run `sweep clean --dry-run --pick-caches Node` to put the npm cache in the Plan.
- Run `sweep clean --dry-run --pick-caches pnpm` to put the pnpm store in the Plan.
- Run `sweep clean --dry-run --pick <model>` and then `sweep clean --delete --plan <file>` to remove one model.

## Driving it with sweep-verify

Preconditions:

- Baseline preconditions from the [index](./README.md) hold.
- The npm cache path below is `$RUN/scratch/home/.npm/_cacache` on Linux and macOS, and `$RUN/scratch/home/AppData/Local/npm-cache/_cacache` on Windows. `"$H" du "$RUN"` of that path is its Size. The Fixture holds the same tree at `$RUN/fixture/home`.
- The pnpm store is `$RUN/scratch/home/.local/share/pnpm/store` on Linux, `$RUN/scratch/home/Library/pnpm/store` on macOS, and `$RUN/scratch/home/AppData/Local/pnpm/store` on Windows. `"$H" du "$RUN"` of that path is its Size. `$RUN/fixture/projects/plain/store` has the same `v3/files` layout and is a Trap.
- The hub is `$RUN/scratch/home/.cache/huggingface/hub`. The models are `models--fake--one` and `models--fake--two` directly inside it. The hub also holds `.locks`, `version.txt` and `datasets--fake--set`, and none of those is a Candidate. `"$H" du "$RUN"` of a model is its Size. The two models share one blob. The model-clean step points `HOME` at `$RUN/fixture/home` and deletes one model there. Run it in its own launch. It changes the Fixture on purpose. The default Pick comes along with `--pick`, so that Clean also takes `projects/stale-app/node_modules`.
- The configuration directory for the setting step is `$RUN/scratch/config`. On Linux, `XDG_CONFIG_HOME` is that directory.

- **Found.** Run `"$H" run "$RUN" scan-shared/found -- scan projects`. Exit status `0`, stderr empty. stdout has `Roots`, the `projects` Root, the npm cache path followed by `added by sweep`, a `Shared caches` heading, and a row for the cache with Kind `Cache`. `fixture-changes.txt` is empty.
- **Size.** Run `"$H" run "$RUN" scan-shared/json -- scan --json projects`. Exit status `0`. The cache's `kind` is `Cache`, `ecosystem` is `Node`, `project` is `""`, `stale` is true, and `size` equals the `du` bytes. `added` is the hub, then the npm cache, then the pnpm store. `roots` ends with the pnpm store.
- **Store.** In that same JSON, the pnpm store's `kind` is `Cache`, `ecosystem` is `pnpm`, `project` is `""`, `stale` is true, and `size` equals `"$H" du "$RUN"` of the store. No `path` is `$RUN/fixture/projects/plain/store`. The store row in `scan-shared/found` has Kind `Cache` and sits under `Shared caches`. The store path is followed by `added by sweep`.
- **Flag off.** Run `"$H" run "$RUN" scan-shared/off -- scan --json --no-shared-caches projects`. Exit status `0`. No `path` is the npm cache or the pnpm store. `added` is `[]`. `roots` is `$RUN/fixture/projects` only. `fixture-changes.txt` is empty.
- **Setting off.** Write `shared_caches = false` into `$RUN/scratch/config/sweep/config.toml`. Run `"$H" run "$RUN" scan-shared/setting -- scan --json projects`. Exit status `0`. The npm cache and the pnpm store are absent and `added` is `[]`. `fixture-changes.txt` is empty.
- **Not picked.** Run `"$H" run "$RUN" scan-shared/plan -- clean --dry-run --plan "$RUN/scratch/cache-plan.json" projects`. Exit status `0`, stderr empty. stdout has `not picked: choose it yourself` and, under it, the npm cache and the pnpm store. The Plan's `roots` include the cache path and the store. Its `candidates` do not. `fixture-changes.txt` is empty.
- **Pick by Ecosystem.** Run `"$H" run "$RUN" scan-shared/pick -- clean --dry-run --plan "$RUN/scratch/cache-pick.json" --pick-caches Node projects`. Exit status `0`. stdout has `picked: named with --pick-caches` and the cache path. The Plan's `candidates` include the cache and not the pnpm store, and its Fingerprint `size` equals the `du` bytes. `fixture-changes.txt` is empty.
- **Pick the store.** Run `"$H" run "$RUN" scan-shared/store-pick -- clean --dry-run --plan "$RUN/scratch/store-pick.json" --pick-caches pnpm projects`. Exit status `0`. stdout has `picked: named with --pick-caches` and the store path. The Plan's `candidates` include the store and not the npm cache, and the store's Fingerprint `size` equals the `du` bytes. `fixture-changes.txt` is empty.
- **Unknown Ecosystem.** Run `"$H" run "$RUN" scan-shared/unknown -- clean --dry-run --plan "$RUN/scratch/cache-unknown.json" --pick-caches Nope projects`. Exit status `2`, stdout empty, stderr names `Nope`. The Plan file does not exist.
- **Models.** Run `"$H" run "$RUN" scan-shared/models -- scan --json projects`. Exit status `0`, stderr empty. `added` includes the hub. No `path` is the hub, `.locks`, `version.txt` or `datasets--fake--set`. Each model's `kind` is `Models`, `ecosystem` is `Hugging Face`, `project` is `""`, `stale` is true, and `size` equals the `du` bytes of that model. `fixture-changes.txt` is empty.
- **Models not picked.** Run `"$H" run "$RUN" scan-shared/models-plan -- clean --dry-run --plan "$RUN/scratch/models-plan.json" projects`. Exit status `0`, stderr empty. Both models are under `not picked: choose it yourself`. The Plan's `candidates` include neither model. Its `roots` include the hub. `fixture-changes.txt` is empty.
- **One model.** In a fresh launch, point `HOME` at `$RUN/fixture/home`. Read the bytes of the blob that `models--fake--two` shares with `models--fake--one` before the Clean. Run `"$H" run "$RUN" scan-shared/models-dry -- clean --dry-run --plan "$RUN/scratch/one-model.json" --pick "$RUN/fixture/home/.cache/huggingface/hub/models--fake--one" projects`. Exit status `0`. `--pick` adds that model to the default Pick, so the Plan's `candidates` hold `models--fake--one` and `projects/stale-app/node_modules`, and not `models--fake--two`. Run `"$H" run "$RUN" scan-shared/models-clean -- clean --delete --plan "$RUN/scratch/one-model.json"`. Exit status `0`, stderr empty. `models--fake--one` and `projects/stale-app/node_modules` are gone. `models--fake--two` is still there, and the shared blob still has the bytes read before the Clean. The hub directory, the npm cache and the pnpm store are still there.
- **Unchanged.** Every step except the model Clean has an empty `fixture-changes.txt`.

## Gotchas

- The helper sets `HOME` and `USERPROFILE` to `$RUN/scratch/home`. A Root outside `$RUN` means that did not happen. A dry run's default Plan is under that home, not in the Fixture.
- The cache is stale because its files are old, and it is still not in the default Pick. The pnpm store and the models are stale for the same reason, and they are still not in the default Pick.
- `--pick-caches pnpm` names the pnpm Ecosystem. It does not pick the npm cache. `--pick-caches Node` does not pick the store.
- The model Clean changes the Fixture. Its proof is that step's listing, not a later doctor.
- `--pick-caches` names an Ecosystem, `Node`, not a path. `--pick` of the cache path also puts it in the Plan.
- On macOS the setting step's configuration file is under `$RUN/scratch/home/Library/Application Support/sweep`, because the helper's `HOME` is that home directory.
