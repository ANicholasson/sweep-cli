# sweep

Finds the disk space that developer tools leave behind and reclaims it safely.

## Language

### What sweep finds

**Candidate**:
A single directory or file that sweep found and believes is safe to reclaim. It is always taken as a whole, so nothing inside a Candidate is a Candidate of its own.
_Avoid_: hit, item, junk, finding, target

**Root**:
A directory a Scan looks beneath: one the user points sweep at, or a Shared cache sweep adds itself. A Scan looks at nothing else, and a Clean never touches a path outside the Roots.
_Avoid_: scan root, base, target directory

**Shared cache**:
A cache an Ecosystem keeps once per user for every Project, such as a download cache or a model cache. sweep finds it at its known location and never picks it for a Plan unless the user does. It is taken whole as one Candidate, or split so that each entry directly inside it is a Candidate of its own. A split Rule may instead keep only the directories whose names begin with a prefix, such as `models--` for each model.
_Avoid_: global cache, system cache, well-known location

**Kind**:
What sort of leftover a Candidate is: Dependencies, Build output, Cache, Models or Worktree. Every Rule names one.
_Avoid_: type, category

**Worktree**:
A linked git worktree, never a repository's main one. It is a Candidate only when nothing in it is uncommitted or untracked, its commits exist on a branch or remote, and it is not locked. An ignored file inside it, such as `.env`, does not keep it from being a Candidate. A Clean takes that file with the Worktree: to the trash by default, and removed permanently with `--delete`.
_Avoid_: checkout, working copy

**Link**:
Anything that makes a path lead somewhere else, such as a symlink or a Windows junction.
_Avoid_: symlink (when junctions are also meant), shortcut

**Size**:
The disk space a Candidate occupies on its own, with each hard-linked file counted once. It can be more than a Clean gets back when the same files are also held elsewhere. A Scan says so when a file inside the Candidate has a hard link outside it.
_Avoid_: weight, footprint

**Ecosystem**:
A toolchain whose leftovers sweep knows, such as Node or Cargo.
_Avoid_: language, platform, plugin

**Rule**:
One pattern in an Ecosystem that recognises a Candidate.
_Avoid_: detector, matcher, plugin

**Reason**:
The sentence a Rule gives for why its Candidates are safe to reclaim.
_Avoid_: justification, explanation

**Project**:
A directory a developer works in, recognised by its Ecosystem's manifest, such as `package.json`.
_Avoid_: repo, workspace, package

**Last used**:
When a Candidate's Project was last worked on: the newest modification among the Project's own files, outside its Candidates. A Candidate with no Project takes the newest modification inside it.
_Avoid_: last accessed, age

**Stale**:
Said of a Candidate whose Last used is older than the threshold the user set. Staleness decides what is picked by default, never what is found.
_Avoid_: old, unused, dead

**Docker data**:
Space held by Docker images and build cache. A Scan reports it, but it is not a Candidate and a Clean never acts on it.

### What sweep does

**Scan**:
Looking for Candidates. A Scan changes nothing.
_Avoid_: search, analyse, sweep (as a verb)

**Ignore**:
Leaving a path out of every Scan because the user said so. Unlike a Skip, it is the user's choice, made before anything is found.
_Avoid_: exclude, hide

**Configuration**:
The per-user file that sets default Roots, the Stale threshold, the Ignore list and whether Shared caches are added. A missing file means the defaults. It cannot switch off a Safety rule or make Delete the default.
_Avoid_: settings, preferences, rc file

**Pick**:
Choosing a Candidate for a Plan. sweep picks every Stale Candidate beneath the Roots the user gave, and the user can pick or unpick any Candidate. For one dry run the Pick can be narrowed to Kinds or Ecosystems, the age that counts as Stale can be changed, and every Candidate can be picked whatever its age. None of those choices picks a Shared cache or Docker data. A Shared cache is picked when the user names it, or names its Ecosystem.
_Avoid_: select, mark, include

**Clean**:
Carrying out a Plan.
_Avoid_: purge, prune, wipe, sweep (as a verb)

**Trash**:
Moving a Candidate to the operating system's trash, where it can be restored.
_Avoid_: remove, recycle, soft delete

**Delete**:
Removing a Candidate permanently. Only on request.
_Avoid_: remove, purge, hard delete

**Reclaimed**:
Said of space that is free again. Trashed space is not reclaimed until the trash is emptied, which sweep never does.
_Avoid_: freed (for trashed space), saved

### Cleaning safely

**Safety rule**:
One of the three rules a Clean can never break and no setting can switch off: the Git rule, the Root rule and the Fingerprint rule.
_Avoid_: check, guard, policy

**Git rule**:
A file git tracks is left in place, except inside a Worktree Candidate that a Clean takes. A Worktree with uncommitted or untracked changes is never a Candidate. An ignored file, such as `.env`, is not an untracked change. It does not keep a linked Worktree from being a Candidate. A Clean takes that file with the Worktree: to the trash by default, and removed permanently with `--delete`. A linked Worktree is a Candidate when nothing in it is uncommitted or untracked, its commits exist on a branch or remote, and it is not locked, even though it holds files git tracks. A Clean moves that Worktree to the trash, tracked files included. `--delete` of that Candidate removes those tracked files permanently. sweep runs no git command that changes a repository, so `git worktree list` then shows that worktree as prunable. It is not a Candidate when it holds another repository's tracked files, when an index flag hides a local edit, when git cannot list a directory inside it, or when it is locked. Any other path that holds a file git tracks is never a Candidate. A path is never a Candidate when git is missing or cannot answer. A linked Worktree that is no longer reclaimable after the Plan is a Skip, including when git no longer tracks its files and when it is locked.

**Root rule**:
sweep never follows a Link out of a Root and never touches a path outside the Roots.

**Fingerprint rule**:
A Candidate whose Fingerprint no longer matches the Plan is a Skip. A Clean renames the Candidate aside inside its Root and compares that moved tree. A Candidate that is its own Root is renamed to a name inside that Root. A mismatch moves the Candidate back. A change to the original path after the rename is not a change to the moved tree. A directory or a Link put at that path stays, and a Link is not followed.

**Plan**:
The exact list of Candidates one Clean will act on, written before anything is touched.
_Avoid_: manifest, selection, queue

**Fingerprint**:
What sweep recorded about a Candidate when the Plan was written. A Clean renames the Candidate aside inside its Root and compares that moved tree with it, just before the tree is trashed or deleted. A Candidate that is its own Root is renamed to a name inside that Root. It is the file identity of the Candidate path, the number of directory entries inside it, its Size and its newest modification. A Link counts as one entry and is not followed.
_Avoid_: snapshot, checksum, hash

**Skip**:
Leaving a Candidate in place during a Clean because a Safety rule said so, reported with that rule. A Fingerprint skip is back at its path, and nothing inside it was removed.
_Avoid_: failure, error

**Leftover**:
A record a Clean leaves when it stops after choosing an aside path and before the Candidate is trashed, deleted, or back at its path. It names the original path and the aside path. It is written beside the Candidate, in the directory that holds the aside name, before the rename, and removed once the Candidate is trashed, deleted, or back at its path. That directory is the Candidate's parent, so every Root that holds the aside name also holds the record. A Candidate that is its own Root has the aside name inside it, so the record is written there. The files that hold it are not part of a Project's Last used. A Scan, a dry run, a Clean and the screen say when one is left.

### Proving it works

**Fixture**:
The fake developer machine the fixture tool builds, holding the Candidates and Traps its Answer key lists.
_Avoid_: test data, sandbox

**Trap**:
A path in the Fixture that looks like a Candidate but must survive a Clean. A Trap that is also a Candidate survives a Clean unless the Plan holds it and it has not changed.
_Avoid_: decoy, negative case

**Answer key**:
The file the fixture tool writes beside the Fixture. It lists every Candidate a Scan must find, with its path and Kind, and every Trap, with the reason a Clean must leave it. It lists the Shared cache Roots the Fixture builds, in the order a Scan prints them. For a Trap that is also a Candidate, that reason holds unless the Plan holds it and it has not changed. It holds no Sizes, because those are checked against the built tree.
_Avoid_: expected results, golden file
