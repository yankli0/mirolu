# Store MachineState on the target Node

Each **Node**'s **MachineState** is persisted on the **Node** itself at `~/.local/state/mirolu/state.json` (mode `0600`, no `sudo`) via its **Transport**, rather than on the controller machine. Each **Node**'s state stays completely isolated from other **Nodes** and remains consistent regardless of which workstation runs `mirolu plan`, `mirolu apply`, or `mirolu status`.

## Considered Options

- **Controller-local per-node files** (`~/.local/state/mirolu/<node>.json` on the operator's host): rejected because managing a remote host from multiple workstations would split and desynchronize state.
- **System-wide on-node path** (`/var/lib/mirolu/state.json`): rejected because reading state during `plan` and `status` would require `sudo` even when no privileged resources are touched.
- **Central remote state backend**: unnecessary operational overhead for a personal fleet.

## Consequences

- `mirolu status -n <node>` opens the **Node**'s **Transport** to read state from the target host instead of reading local disk.
- `MachineState.Resources` stays a flat map keyed by `Resource.ID()` (with `Module` stored as metadata on each entry) so moving a **Resource** between **Modules** preserves history without creating false **Orphans**.
