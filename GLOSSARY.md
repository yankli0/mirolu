# Mirolu

Mirolu is a declarative infrastructure automation CLI that converges a personal fleet of Linux hosts to their declared configuration.

## Language

**Node**:
A single target host managed by Mirolu, identified by name and paired with its **Transport**, static **Facts**, and **Modules**.
_Avoid_: Host, machine, server, target

**Transport**:
The execution channel through which Mirolu runs commands and reads or writes files on a **Node** (such as local execution or SSH).
_Avoid_: Connection, runner, executor, backend

**Resource**:
An atomic, idempotent unit of desired state on a **Node** that can check drift and apply convergence.
_Avoid_: Task, step, tool, unit, item

**Module**:
A named declarative group of **Resources** resolved for a **Node**.
_Avoid_: Role, playbook, plugin, package

**Change**:
The planned or applied transition (`noop`, `create`, `update`, or `failed`) for a single **Resource** during a run.
_Avoid_: Diff, delta, event, operation

**Plan**:
The ordered set of **Changes**, pending **Triggers**, and **Orphans** computed for a **Node** during a read-only check or apply pass.
_Avoid_: Preview, dry-run report, execution graph

**Trigger**:
A post-apply reaction invoked once at the end of a successful apply pass on a **Resource** when another **Resource** that notifies it changes.
_Avoid_: Handler, hook, callback, signal

**MachineState**:
The per-**Node** record of previously applied **Resources**, stored on the **Node** itself so each **Node** owns its own isolated state.
_Avoid_: Lockfile, cache, inventory state, ledger

**Orphan**:
A **Resource** ID recorded in a **Node**'s **MachineState** that is no longer declared for that **Node**; reported read-only in v1 and never deleted automatically.
_Avoid_: Stale resource, unmanaged resource, leftover

**Facts**:
Static per-**Node** key-value attributes supplied by the **Inventory** or caller (never probed automatically by the engine in v1).
_Avoid_: Vars, metadata, host info, probes

**Inventory**:
The source that loads declarative **Nodes**, their **Transports**, **Modules**, and **Resources**.
_Avoid_: Catalog, registry, fleet file, manifest

**Decoder**:
The format adapter that parses raw configuration files into structured maps for decoding into typed **Resource** or **Transport** structs.
_Avoid_: Parser, unmarshaler, loader

**Secret**:
A sensitive value or file encrypted at rest in the **Inventory** repository and decrypted in memory on the controller for delivery to a **Node**, automatically marking the consuming **Resource** as sensitive.
_Avoid_: Credential, vault entry, token, encrypted var
