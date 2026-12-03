# Deduplicated end-of-apply Trigger hooks

**Resources** that need to trigger another **Resource** upon change (such as reloading a systemd or Quadlet unit after a config file updates) implement optional `Notifier` (`Notifies() []string`) and `Triggerable` (`Trigger(ctx, rc) error`) interfaces in `pkg/core`. The engine validates all notification targets at DAG build time, collects notified IDs whenever a notifier's `Apply` succeeds with a change, deduplicates them, and runs each `Trigger` once at the end of a successful `Apply` pass in DAG order.

## Considered Options

- **`DependsOn()` only (no notification hook)**: rejected because multi-file configs (e.g., Caddyfile + site snippets, Quadlet units) would force either monolithic resources or redundant reloads.
- **Immediate inline trigger execution**: rejected because multiple files notifying the same service would restart/reload it repeatedly with partially updated configuration.

## Consequences

- If an `Apply` step fails partway through, queued **Triggers** do not run, preventing a service from reloading against half-applied configuration.
- `Plan` surfaces planned trigger target IDs during dry-run without executing them.
