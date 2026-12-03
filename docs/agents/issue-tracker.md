# Issue tracker: Linear

Issues and specs for this repo live in **Linear** under team **Mirolu** (`MRL`) and project **Mirolu** (`P-MRL-4`). Use the `linear_linear` MCP server tools for all operations.

## Conventions

- **Create an issue**: `save_issue` with `team: "Mirolu"`, `project: "Mirolu"`, `title`, `description`, and optional `labels` / `state` / `milestone`.
- **Read an issue**: `get_issue` with `id: "MRL-<N>"` (include relations when checking blockers) and `list_comments` with `issueId: "MRL-<N>"`.
- **List issues**: `list_issues` with `team: "Mirolu"`, `project: "Mirolu"`, and optional `state`, `label`, `parentId`, `assignee` filters.
- **Make an issue a sub-issue of a parent**: `save_issue` with `parentId: "MRL-<parent>"`.
- **Blocking**: Linear's **native issue relations** (`blockedBy` / `blocks` on `save_issue`, and `removeBlockedBy` / `removeBlocks` to clear). A ticket is unblocked when every issue in `blockedBy` is in a completed (`Done`) or canceled (`Canceled` / `Duplicate`) state.
- **Comment on an issue**: `save_comment` with `issueId: "MRL-<N>"`, `body: "..."`.
- **Apply / remove labels**: `save_issue` with `id: "MRL-<N>"` and `addLabels: [...]` or `removeLabels: [...]`. Create missing labels with `save_issue_label` (`team: "Mirolu"`).
- **Close**: post the explanation with `save_comment`, then `save_issue` with `id: "MRL-<N>"`, `state: "Done"` (or `"Canceled"` when ruling out of scope / `wontfix`).

## When a skill says "publish to the issue tracker"

Create a Linear issue in team `Mirolu` (`MRL`), project `Mirolu` (`P-MRL-4`).

## When a skill says "fetch the relevant ticket"

Read it with `get_issue` and `list_comments` as in **Read an issue** above.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single Linear issue with **sub-issues** as tickets.

- **Map**: a single issue in team `Mirolu` / project `Mirolu` labelled `wayfinder:map`, holding the Destination / Notes / Decisions-so-far / Not-yet-specified / Out-of-scope body.
- **Child ticket**: a sub-issue created with `parentId: "<map-id>"` and labelled `wayfinder:<type>` (`wayfinder:research`, `wayfinder:prototype`, `wayfinder:grilling`, or `wayfinder:task`). Ensure labels exist via `save_issue_label` if needed.
- **Blocking**: Linear native `blockedBy` / `blocks` relations on `save_issue`, wired in a second pass after creating the child issues.
- **Frontier query**: `list_issues` with `team: "Mirolu"`, `parentId: "<map-id>"`, `assignee: "null"` (unclaimed), keeping only issues whose `statusType` is not `completed`/`canceled` and checking via `get_issue` that all `blockedBy` issues are completed/canceled. Take the first unblocked ticket.
- **Claim**: `save_issue` with `id: "<ticket-id>"`, `assignee: "me"`, `state: "In Progress"` — the session's first write.
- **Resolve**: `save_comment` with the resolution answer, then `save_issue` with `state: "Done"` (or `"Canceled"` if ruled out of scope), then update the map's `## Decisions so far` (or `## Out of scope`) via `save_issue` (`patch`).
