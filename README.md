# sweep

Find and safely reclaim disk space used by developer junk: dependency
folders, build output, caches and stale git worktrees. Works on
Windows, Linux and macOS.

Status: early development. A Clean is not yet meant for a real directory
(#126, #127, #128, #134, #135).

## Usage

    sweep

With no arguments, and when standard input and standard output are a
terminal, sweep opens a list of the Candidates a Scan would find. They
are grouped by Project. Each row shows a tick, the Size, the Kind, Last
used and the path. A row is cut to the terminal width by the columns it
takes on screen, and a cut path keeps its end. Stale Candidates beneath
the Roots the user gave start ticked. Shared caches are in their own section and start unticked. Docker
data is shown on its own line and cannot be ticked. The Reason for the
highlighted Candidate is shown. A total of how many Candidates and how
much Size are picked updates with every tick. `j` and `k` move, `t`
ticks, `u` unticks and `q` quits. A Candidate that holds an Ignore path
is left off the list, because a Clean would remove that path.

Enter opens a review of the ticked Candidates that will be moved to the
trash, and the total. The Plan, including each Fingerprint, is recorded
then. The review shows those Sizes and that total. If that record
fails, the list returns with the error under the keys and the ticks
kept. Nothing is moved yet. `j` and `k` move through that review, and
the total stays on screen. `n` returns to the list and the ticks stay.
`y` confirms. Confirming writes that Plan and runs the same Clean as
`sweep clean --plan`, renaming each Candidate aside and re-checking the
Git rule, the Root rule and the Fingerprint of that moved tree. The
screen then shows what was moved to the trash, each Skip with its rule,
and each failure. `j` and `k` move
through that report, and quit stays on screen. Trashed space is
described as moved to the trash. `q` leaves that screen. Quitting from
the list, or from the review, writes no Plan and removes nothing.

When there is no interactive terminal, sweep says so and points at
`sweep scan`.

The exit status is 0 when the user quits without confirming, or when
every Candidate in the confirmed Plan was moved. It is 1 when the
terminal cannot be read or the drawing cannot be written, when a
confirmed Clean skipped or could not move a Candidate, or when the Plan
cannot be written. It is 2 when there is no interactive terminal, the
configuration file is rejected, or a Root is not a directory, in which
case the screen does not open, and when the Plan path is refused.

    sweep scan [--json] [--no-shared-caches] [Root...]

A Scan looks beneath each Root. Roots come from the command line first,
then the configuration file, then the current directory. It also adds
each known Shared cache as a Root of its own, inside the home directory,
unless the shared-caches setting is off or `--no-shared-caches` is given.
A location outside the home directory is never added. Added Roots are
marked `added by sweep`. It lists every
Candidate a Rule recognises, such as a `node_modules` beside a
`package.json`, with its Size, Kind, path and Reason. A control
character in a path or a name is shown as text in that table, the dry
run, the Clean's report, the screen and an error message. The JSON
keeps the real path. A Root that is a
Link is resolved once, and a Link beneath a Root is not followed. It
groups Candidates by Project. Shared caches are listed in their own
group, apart from the Candidates beneath the Roots the user gave. Last used is the newest modification among
that Project's own files, outside its Candidates, and never an access
time. A Candidate last used more than 30 days ago is marked Stale, unless
the configuration file sets another threshold. A Candidate with no Project
takes the newest modification inside it. The Scan leaves out a path that
holds a file git tracks, and a path when git is missing or cannot answer.
A linked worktree is listed when nothing in it is uncommitted or untracked,
its commits exist on a branch or remote, and it is not locked. An ignored
file inside it, such as `.env`, does not keep it from being listed. A
Clean takes that file with the worktree: to the trash by default, and
removed permanently with `--delete`. It is a Candidate of
Kind Worktree, it has no Project, and the repository's main worktree is
never a Candidate. A path outside a work tree is still listed,
and so is a path inside one that holds nothing git tracks. When git is missing or cannot answer, the
table names each kept path under `Git could not answer, so a path it might
track is not a Candidate`. The JSON lists the same paths in `unanswered`,
each with the error `git could not answer`. That list is empty when git
could answer. It leaves out a path on the Ignore list,
and everything beneath it, from the report. Last used still counts the
files there, so an Ignore does not by itself make a Candidate Stale. It prints the configuration file it read, or
`none`, and the Roots it used, and it changes nothing. `--json` prints the
same as one JSON document with a `version` field, a `configuration`
field and an `added` list of the Roots sweep added. Those paths are also
in `roots`. Each Candidate carries its Project's path, `last_used` and
`stale`. A Shared cache has an empty `project`. A Size is in bytes in the JSON, and it is what `du -s` reports
for the path, with each hard-linked file counted once. When a file inside
a Candidate has a hard link outside it, the table names that Candidate
under `Held elsewhere, so this Size may be more than a Clean gets back`,
and the JSON sets `held_elsewhere` to true. When every hard link to those
files is inside the Candidate, that section is absent and `held_elsewhere`
is false.

The configuration file is `config.toml` in the `sweep` directory of the
operating system's per-user configuration directory: `$XDG_CONFIG_HOME` or
`~/.config` on Linux, `~/Library/Application Support` on macOS, and
`%AppData%` on Windows. A missing file means the defaults. The format is
TOML and the only keys are these:

    roots = ["/path/to/projects"]
    stale_days = 30
    ignore = ["/path/to/keep"]
    shared_caches = true

`roots` and `ignore` are absolute paths. A Link in an Ignore path is
followed, including one earlier than the last component. `stale_days` is a whole number of
days and replaces the 30-day threshold, and zero means a Candidate is
Stale when its Last used is before now. `shared_caches` is the
shared-caches setting. It is on when the key is absent. On, a Scan adds
each known Shared cache as a Root inside
the home directory and lists it in its own group. A Shared cache is one
Candidate, unless its Rule splits it: then each entry directly inside it
is a Candidate and the cache directory is not, and nothing inside an
entry is a Candidate either. The Ecosystems are:

| Ecosystem | In a Project | Shared cache |
| --- | --- | --- |
| bun | | `.bun/install/cache` on Linux, macOS and Windows. sweep does not read `BUN_INSTALL_CACHE_DIR`, `BUN_INSTALL`, a bunfig `[install.cache]` directory or `XDG_CACHE_HOME`. The same path outside the home directory is not a Candidate. |
| Cargo | `target` beside `Cargo.toml` | `.cargo/registry` on Linux, macOS and Windows. sweep does not read `CARGO_HOME` or a registry path in Cargo config. The Candidate is `registry`. `.cargo`, `.cargo/bin`, `.cargo/git` and `config.toml` are left in place. The same path outside the home directory is not a Candidate. |
| Git | a linked worktree | |
| Hugging Face | | `.cache/huggingface/hub` inside the home directory, split, so each directory named `models--*` directly inside it is a Candidate of Kind Models. Any other entry is not, and the hub directory is not. |
| Node | `node_modules` beside `package.json` | `.npm/_cacache` on Linux and macOS, and `AppData/Local/npm-cache/_cacache` on Windows. |
| pnpm | | `.local/share/pnpm/store` on Linux, `Library/pnpm/store` on macOS, and `AppData/Local/pnpm/store` on Windows. sweep does not read a configured store path. A directory that only looks like the store is not a Candidate. |
| yarn | `.yarn/cache` beside `package.json`. The rest of `.yarn` is left in place. A `.yarn/cache` with no `package.json` beside `.yarn` is not a Candidate. | `.cache/yarn` on Linux, `Library/Caches/Yarn` on macOS, and `AppData/Local/Yarn/Cache` on Windows. sweep does not read `YARN_CACHE_FOLDER`, a `cache-folder` setting or `XDG_CACHE_HOME`. `.yarn/berry/cache` inside the home directory is not a Candidate. |

Off, a Scan looks only
beneath the Roots the user gave. `--no-shared-caches` turns it off for
one run. A malformed file is an error that
names the file. An unknown key or a bad value is an error that names the
key, and nothing is scanned. No key can switch off a Safety rule or make
Delete the default.

A Scan also prints one line of Docker data: the space Docker images and
build cache hold, marked `reported only`. It is not a Candidate, it is
never a row of the table, and no flag makes it part of a Pick. `--json`
carries it in `dockerData` (`size` in bytes, and `mark`) and never in
`candidates`. When Docker is missing or not running, the line says so and
the Scan still exits zero. The size is the Images total plus the Build
Cache total from `docker system df`.

The exit status is 0 when the Scan read everything and git could answer,
1 when something beneath a Root could not be read, when git is missing or
could not answer, when a Leftover record is left, or when the output
could not be written, and 2 when the command line is wrong or a Root is
not a directory, in which case nothing is scanned. A Leftover names the
original path and the aside path.

    sweep clean --dry-run [--plan file] [--pick path] [--pick-caches Ecosystem] [--kind Kind] [--ecosystem Name] [--stale-days n] [--all] [--no-shared-caches] [Root...]

`sweep clean --dry-run` reads the same configuration file a Scan reads.
Roots come from the command line first, then the file, then the current
directory. The file's Stale threshold decides what is Stale, unless
`--stale-days` is set. A path on the Ignore list, and everything beneath
it, is left out, so a Plan never holds one. A Candidate that holds an
Ignore path is left out for the same reason. `--pick` of such a path is
refused, and the message names the path. It prints the configuration file
it read, or `none`, and the Roots it used, marking a Root sweep added. It
picks every Stale Candidate beneath the Roots the user gave and writes a
Plan. `--kind` keeps only the named Kinds, and `--ecosystem` keeps only
the named Ecosystems. Each may be repeated. A Kind is Dependencies, Build
output, Cache, Models or Worktree. An Ecosystem is one sweep knows, such
as Node or Cargo. An unknown name is a usage error. `--stale-days` is a
whole number of days and replaces the threshold for this run, including
one from the configuration file. Zero means a Candidate is Stale when its
Last used is before now. `--all` picks every Candidate whatever its age.
None of `--kind`, `--ecosystem`, `--stale-days` or `--all` picks a Shared
cache or Docker data. A Shared cache is `not picked: choose it yourself`
until `--pick` names it or `--pick-caches` names its Ecosystem. `--pick`
adds that Candidate even when a narrowing flag would leave it out. Each
row is `picked` or `not picked` with the reason that decided it: `Stale`,
`used recently`, `named with --pick`, `named with --pick-caches`, `--all`,
`older than --stale-days n`, `newer than --stale-days n`,
`not named with --kind`, `not named with --ecosystem` or
`choose it yourself`, and with its Size, Kind and path. The Plan is a
JSON file with a `version` field. It records the Roots, including the ones
sweep added, and each picked Candidate with its Fingerprint: the file identity
of the Candidate, the number of directory entries inside it, its Size and
its newest modification. A Link counts as one entry and is not followed.
The default file is `sweep/plan.json` in the operating system's per-user
cache directory: `$XDG_CACHE_HOME` or `~/.cache` on Linux,
`~/Library/Caches` on macOS, and `%LocalAppData%` on Windows. The dry run
prints that full path. `--plan` names another file. The Plan is never
written inside a Candidate, an Ignore path, or a Project the Scan found.
That refusal happens before anything is written. A file that already
exists is replaced only when it is an earlier Plan. Any other existing
file is left as it was, and the dry run writes nothing. Nothing is
removed. The run ends with how many Candidates and how much Size are in
the Plan, what was left out, and how to add one with `--pick`.

The exit status is 0 when the Plan is written and the dry run read
everything, 1 when something could not be read, a Leftover record is left,
or the Plan or the output could not be written, and 2 when the command line is wrong, a Root is not
a directory, the configuration file is rejected, a `--pick` path is not a
Candidate (including one on the Ignore list), a Kind or an Ecosystem is
not one sweep knows, `--pick-caches` names an Ecosystem with no Shared
cache, `--stale-days` is not a whole number of days, or the
Plan would be written inside a Candidate, an Ignore path, or a Project.
A usage error writes no Plan.

    sweep clean --plan file [--delete]

`sweep clean --plan file` carries out exactly the Plan in that file.
Immediately before it takes a Candidate it re-checks the Git rule and the
Root rule, renames the Candidate aside inside its Root, and
re-checks the Fingerprint of that moved tree. A Candidate that fails the
Git rule or the Root rule is a Skip, and nothing inside it is touched. A
Fingerprint that does not match moves the Candidate back, and nothing
inside it is removed. A change to the original path after the rename is
not a change to the moved tree. A directory or a Link put at that path
stays, and a Link is not followed. The Root rule
reaches the Candidate from a Root one component at a time and does not
follow a Link, so a directory above the Candidate that was swapped for a
Link is a Skip. A Candidate that holds a directory sweep cannot read is a
Skip under the Git rule, because a repository with tracked files could be
inside it. Every other Candidate is moved to the trash. On Linux that is
`$XDG_DATA_HOME/Trash`, or `~/.local/share/Trash` when `XDG_DATA_HOME` is
unset. On macOS a Candidate on the same volume as the home directory goes
to `~/.Trash`, and one on another volume goes to that volume's
`.Trashes/<user id>`. On Windows it is the Recycle Bin. A set
`XDG_DATA_HOME` names a trash directory instead, on Windows as on Linux,
so a run can keep the machine's own trash untouched. A Candidate the trash
cannot take is reported as a failure and left in place. sweep does not
delete it, and the rest of the Plan continues.
The summary lists what was moved to the trash, what was skipped and what
failed. Space that was moved is not called reclaimed. Before the rename,
the original path and the aside path are recorded beside the Candidate,
in the directory that holds the aside name. The record is removed once
the Candidate is trashed, deleted, or back at its path. A later Clean puts every leftover back before it does anything else,
and says so. It does not replace a path that is already there. A Candidate
that is its own Root gets its children back. An interrupt from the keyboard
finishes the Candidate in hand or moves it back, and the summary names the
Candidates that were not reached.

`--delete` makes that one run Delete instead of Trash. The output says
the removal is permanent before anything is removed. Delete uses the same
rename and the same three Safety rules. The summary lists what
was deleted and calls that space reclaimed. A Candidate that could not
be deleted is a failure, and the rest of the Plan continues. No
configuration key can make Delete the default. `--delete` on a dry run
is a usage error, and nothing is removed.

The exit status is 0 when every Candidate in the Plan was moved or
deleted, 1 when a Candidate was skipped or could not be moved or
deleted, when a leftover was put back or stayed, or when a Candidate
was not reached, and 2 when the Plan is missing from the command, is malformed
or has an unknown version, a Root or a Candidate is not a clean absolute
path, `--delete` is set on a dry run, or this operating system has no
trash yet.
A refused Clean removes nothing. `--delete` does not use the trash, so
the last of those refusals applies only to a Clean that moves.

## Safety rules

sweep deletes files, so these rules are non-negotiable:

1. A file git tracks is left in place, except inside a worktree Candidate
   that a Clean takes. A worktree with uncommitted or untracked changes is
   never a Candidate. An ignored file, such as `.env`, is not an untracked
   change. It does not keep a linked worktree from being a Candidate. A
   Clean takes that file with the worktree: to the trash by default, and
   removed permanently with `--delete`. A linked worktree
   that is clean, whose commits exist on a branch or remote, and that is
   not locked, is moved to the trash like any other Candidate, tracked
   files included. `--delete` of that Candidate removes those tracked files
   permanently. sweep runs no git command that changes a repository, so
   `git worktree list` then shows that worktree as prunable. A worktree
   that gains an uncommitted change after the Plan is a Skip under this
   rule. So is one that is locked, one that holds another repository's
   tracked files, one whose index hides a local edit, and one that git no
   longer tracks.
2. Never follow a link (a symlink, or a junction on Windows) out of a
   root, and never touch a path outside the roots.
3. A Clean renames the Candidate aside inside its Root and compares that
   moved tree with its Fingerprint. Before the rename it records the
   original path and the aside path beside the Candidate, in the directory
   that holds the aside name. The record is removed once the Candidate is
   trashed, deleted, or back at its path. A Candidate
   that is its own Root is renamed to a name inside that Root. A Candidate
   whose renamed tree no longer matches the Plan is a Skip. A mismatch moves
   the Candidate back. A change to the original path after the rename is not
   a change to the moved tree.
   A directory or a Link put at that path stays, and a Link is not
   followed.

A Scan does not close one case. A directory above the one being listed can be swapped for a Link and then followed. A Clean must.

Deleted items go to the OS trash by default. Permanent delete is opt-in.

## The gate

One script decides whether a change is acceptable:

    scripts/verify.sh

It needs Go, bash and golangci-lint at the version in
`.golangci-lint-version`. To install golangci-lint, follow
[its local install guide](https://golangci-lint.run/docs/welcome/install/local/)
and install the binary release of that version, not `go install`. On
Windows, run the gate from Git Bash.
It stops at the first step that fails and exits non-zero:

1. `go run ./tools/boundaries` holds the three boundaries of
   [the package layout](docs/adr/0001-hexagonal-packages-with-feature-folders.md):
   `internal/domain` does no IO, `internal/system/trash` is the only
   package that trashes or deletes anything, and `cmd/sweep` is the only
   package that imports an adapter from `internal/system`, so the report
   and the interactive screen never import one. It reads every
   Go file, so a file for another operating system is checked on yours.
2. `gofmt -l .` lists no file, so every Go file is formatted.
3. `go build ./...`
4. `go vet ./...`
5. `golangci-lint run ./...` runs errcheck, govet, ineffassign, staticcheck
   and unused, as configured in `.golangci.yml`. The step fails first if
   golangci-lint is missing or is not the version in
   `.golangci-lint-version`.
6. `go test -count=1 ./...` runs every test, none from the cache, because
   the end-to-end test builds the fixture tool, which the cache cannot see.
   That test builds the Fixture and the `sweep` binary, runs one against
   the other and compares each Size with `du`, so `git` and `du` must be on
   the PATH. Git Bash brings both on Windows.

Re-run the Fingerprint check when the clean feature changes.

    go run ./tools/fingerprint

It exits 0 when a Candidate that changed since the Plan is never
removed. The default is the rename-aside model. Trash and Delete are
both in the check.
`go run ./tools/fingerprint -twostep` is the old two-step model and
exits non-zero. `go run ./tools/fingerprint -broken` drops the
re-check and exits non-zero. The result is recorded in
[tools/fingerprint/result.md](tools/fingerprint/result.md).

A change is done when the gate passes.
