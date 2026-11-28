# Fingerprint rule

The property is that a Candidate that changed since the Plan is never removed.

The model is one Candidate. A Clean judges each Candidate on its own. The other actor can change the Candidate while it is still on disk, before the Plan, after the Plan, after the re-check, and after a Skip.

Re-run `go run ./tools/fingerprint` when the clean feature changes.

## Real design

The real design does not hold. The re-check and the removal are two steps. The other actor changes the Candidate between those steps. Trash or Delete still happens.

`go run ./tools/fingerprint` prints this and exits 1.

```
Real design.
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

## Chosen fix

Make the re-check and the removal one step. A Candidate whose Fingerprint no longer matches is a Skip. The other actor cannot change the Candidate between the comparison and the removal.

`go run ./tools/fingerprint -fixed` prints this and exits 0.

```
Chosen fix.
The Fingerprint rule holds.
A Candidate that changed since the Plan is never removed.
Trash and Delete can each take a Candidate that still matches the Plan.
A changed Candidate can be a Skip.
```

The fix is not applied to Clean.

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
