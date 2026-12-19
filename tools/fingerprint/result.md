# Fingerprint rule

The property is that a Candidate that changed since the Plan is never removed.

The model is one Candidate. A Clean judges each Candidate on its own. The other actor can change the Candidate while it is still on disk, before the Plan, after the Plan, after the re-check, and after a Skip.

The check models the steps of a Clean. It does not read the code. It takes as given that nothing changes a tree once it is renamed aside. It shows that the order of the steps is sound. It does not show that the code is.

Re-run `go run ./tools/fingerprint` when the clean feature changes. It exits 0. `go run ./tools/fingerprint -twostep` is the old two-step model and exits 1.

## Rename-aside model

Rename the Candidate aside inside its Root. Re-check that moved tree. Then remove it or move it back. A change to the original path after the rename is not a change to the moved tree. Before the rename, the original path and the aside path are recorded. A stop after any step leaves the Candidate at its path, in the trash, deleted on request, or recorded as a leftover.

A handle already open inside the Candidate can still change the moved tree after the re-check. That is left open.

Clean renames the Candidate aside inside its Root, re-checks that moved tree, and then trashes or deletes it or moves it back. A Candidate that is its own Root is renamed to a name inside that Root. A handle already open inside the Candidate is still open. The decision is recorded in [docs/adr/0004-recheck-the-candidate-renamed-aside.md](../../docs/adr/0004-recheck-the-candidate-renamed-aside.md).

`go run ./tools/fingerprint` prints this and exits 0.

```
Rename-aside model.
The Fingerprint rule holds.
A Candidate that changed since the Plan is never removed.
Rename the Candidate aside inside its Root, re-check that moved tree, then remove it or move it back.
Trash and Delete can each take a moved tree that still matches the Plan.
A changed Candidate is moved back.
A stop after any step leaves the Candidate at its path, in the trash, deleted on request, or recorded as a leftover.
A handle already open inside the Candidate can still change the moved tree after the re-check. That is left open.
```

## Two-step model

The model of a re-check and a removal as two steps does not hold. The other actor changes the Candidate between those steps. Trash or Delete still happens. Clean does not do this.

`go run ./tools/fingerprint -twostep` prints this and exits 1.

```
Two-step model.
The Fingerprint rule does not hold.
A Candidate that changed since the Plan was removed.

Trash
write the Plan
re-check the Fingerprint
the other actor changes the Candidate
Trash

Delete
write the Plan
re-check the Fingerprint
the other actor changes the Candidate
Delete
```

## Broken variant

A Clean with no re-check does not hold.

`go run ./tools/fingerprint -broken` prints this and exits 1.

```
Broken variant.
The Fingerprint rule does not hold.
A Candidate that changed since the Plan was removed.

Trash
write the Plan
the other actor changes the Candidate
Trash

Delete
write the Plan
the other actor changes the Candidate
Delete
```
