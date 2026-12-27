# Selection manifests

A selection manifest records a reviewed candidate set for a later dry run. It is versioned JSON and includes the scan root, creation time, exclusions, and each candidate's path, category, type, size, and modification time.

Export a reviewed set:

```sh
reclaimit analyze --root ~/projects --older-than 30d --export-selection selection.json --format markdown
```

Import validates the manifest before it can affect a report or cleanup:

```sh
reclaimit clean --root ~/projects --import-selection selection.json --dry-run
```

Safety rules:

- unsupported schema versions and root mismatches fail closed before filesystem mutation;
- missing or changed candidates are excluded and reported as `selection_mismatches` in JSON;
- import is never an implicit `--yes` and never bypasses the normal cleanup verification;
- the manifest is written with owner-only permissions (`0600`);
- paths are compared using the platform's canonical cleaned path semantics.

The manifest is a review aid, not proof that a candidate is disposable. Re-run a dry run and inspect the report before confirming deletion.

## Explicit cleanup plans

For a named artifact that can be reviewed and applied later, export a cleanup
plan instead of relying on a selection manifest:

```sh
reclaimit analyze --root ~/projects --export-plan cleanup-plan.json
reclaimit clean --root ~/projects --plan cleanup-plan.json --dry-run
reclaimit clean --root ~/projects --plan cleanup-plan.json --yes
```

A cleanup plan is versioned JSON with `action: "delete"`, the original scan
root, and the candidate identity snapshot. `--plan` is accepted only by
`clean`. It rejects unsupported schemas, root mismatches, paths outside the
original root, missing or changed candidates, and unsupported category changes.
Any mismatch aborts the complete plan before deletion begins. `--dry-run` is
still non-destructive, while `--yes` is the explicit apply confirmation.

Plans must also match the built-in rule catalog version recorded at scan time.
Catalog version 2 includes the curated R04/R05 policy additions and rejects
plans created with version 1; create and review a fresh plan from a new scan.

Plans contain real filesystem paths and are written with owner-only permissions
(`0600`); do not publish or attach them to public reports.

## Planning for free-space target

`--target-free-bytes` treats its value as the available free-space target. The
planner subtracts current available space to get the additional bytes needed,
then ranks only already selected low-risk candidates using verified inactive
activity, regeneration cost, and a stable path tie-breaker. Review, opt-in,
protected, or unknown-risk findings, candidates without explicit
inactive-process evidence, unknown regeneration cost, and project keep/review
controls are not added to the plan. Nested candidate paths are counted once.

```sh
reclaimit analyze --root ~/projects --target-free-bytes 10737418240 --export-plan cleanup-plan.json --format markdown
```

The report includes the current and requested available-space values, estimated
reclaim, and any unmet target. If safe selected candidates cannot meet the
target, the plan reports the shortfall without widening the risk profile or
including ineligible findings. An already met target produces an empty plan.
The exported file is still the existing immutable cleanup plan; it does not
delete anything and still requires the normal dry-run and explicit `--yes`
confirmation to apply. Process activity is inspected read-only for target
planning; unsupported platforms remain unknown and therefore contribute no
planned bytes.
