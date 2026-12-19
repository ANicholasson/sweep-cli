# Re-check the Candidate renamed aside

A Clean re-checks the Fingerprint and then trashes or deletes. Those are two steps. Another actor can change the Candidate between them, and a Candidate that changed since the Plan is removed (decided 2026-11-28). The shortest counterexample is the same for Trash and for Delete: write the Plan, re-check the Fingerprint, the other actor changes the Candidate, then Trash or Delete. A file added inside the Candidate after the re-check is still trashed or deleted. On Delete that file was not in the Plan, and the removal is permanent.

The chosen fix renames the Candidate aside inside its Root, re-checks that moved tree, and then removes it or moves it back. A change to the original path after the rename is not a change to the moved tree. If the Fingerprint still matches, Trash or Delete the moved tree. If it does not, move the Candidate back.

A handle already open inside the Candidate can still change the moved tree after the re-check. The rename does not close that handle. That is left open.

Clean renames the Candidate aside inside its Root, re-checks that moved tree, and then trashes or deletes it or moves it back. A Candidate that is its own Root is renamed to a name inside that Root.

Before the rename, Clean writes a record beside the Candidate, in the directory that holds the aside name, of the original path and the aside path, and syncs it. That directory is the Candidate's parent, so a Root that is not writable can still record a Candidate beneath it, and a narrower Root that holds the aside name can read the record. A Candidate that is its own Root has the aside name inside it, so the record is written there. The record is removed once the Candidate is trashed, deleted, or back at its path. A stop at each step leaves:

1. Before the record. The Candidate is at its path. There is no record.
2. After the record and before the rename. The Candidate is at its path. The record names an aside path that is not there yet. The next Clean removes the record.
3. After the rename and before the re-check. The Candidate is at the aside path and the record is left beside it. A Candidate that is its own Root may have only some of its children in the aside directory. The record stays in that Root.
4. After the re-check and before the removal or the move back. The Candidate is still at the aside path and the record is left.
5. After the move back and before the record is removed. The Candidate is at its path. The next Clean removes the record.
6. After Trash and before the record is removed. The Candidate is in the trash. The next Clean removes the record.
7. After Delete and before the record is removed. The Candidate is deleted. The next Clean removes the record.
8. After the record is removed. The Candidate is at its path, in the trash, or deleted. No record is left.

A keyboard interrupt finishes the Candidate in hand or moves it back before the process ends. The summary names the Candidates that were not reached. A stop that is not that interrupt, including the process being killed, leaves the record from the step above. The next Clean puts every leftover back before it does anything else. It does not replace a path that is already there. A leftover of a Candidate that is its own Root gets its children back in the Root, except a name that is already there.

## Considered Options

- **One step that compares the Fingerprint and removes the Candidate together.** Rejected: no filesystem compares a directory tree and removes it as one operation. Delete walks the tree and removes one name at a time. A step that a check only declares atomic cannot be built.
- **Leave the re-check and the removal as two steps.** Rejected: the counterexample above removes a Candidate that changed since the Plan.

## Consequences

- The removal acts on the tree that was re-checked, not on whatever is at the original path when the removal runs.
- A change to the original path after the rename stays there. Moving the Candidate back puts that tree at its path again, and nothing inside it was removed. The empty directory left when a Candidate is its own Root is removed only when it is still that same directory. A directory or a Link put at the original path stays, and a Link is not followed. The size compared for that Candidate uses the allocation of its directory from before the rename.
- A handle already open inside the Candidate is not covered. A write through that handle after the re-check can still be trashed or deleted.
- Clean does this for Trash and for Delete.
