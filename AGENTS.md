# AGENTS.md — Mirolu Engineering & Agent Guidelines

## 1. What Mirolu Is

Mirolu is a **standalone Go 1.27.4 binary** for declarative infrastructure automation on Fedora 44/45. This repo (`github.com/yankli0/mirolu`) ships the CLI, DAG engine, internal registry, built-in transports (`local`, `ssh`), built-in resources (`cmd`, `fs`, `dnf`, `git`, `mise`, `user`, `system`), and the **public plugin SDK (`pkg/core`, `pkg/plugin`)**. Personal fleet config (`brisingamen`, `gleipnir`, `geko`) lives in a **separate TOML config + dotfiles repo**. Never add personal data (names, emails, hostnames, dotfiles) to this repo.

### Architecture Split
- **Public SDK (`pkg/`)** — Only contracts needed by external plugins:
  - `pkg/core` (`$gostd` only): `Transport`, `Resource` + `Change`/`Action`, `ResourceProvider` (namespace + sub-resources like `dnf.repo`, `dnf.packages`), `Facts` + `ResourceState` + `MachineState` + `ResourceContext`, `Module`, `Inventory`.
  - `pkg/plugin` (Stage 6): stdio JSON-RPC 2.0 wire protocol & `ServeResource`/`ServeTransport` helpers.
- **Tool Internals (`internal/`)** — Never exposed outside the tool:
  - `internal/registry`: maps transport names and qualified resource types to built-in or external plugin factories.
  - `internal/engine`: owns `Plan`, facts probe, `MachineState` persistence, DAG (`Requires` + `Provides`/`Needs` + `Notifies`), and plan/apply loop.
  - `internal/transports/{local,fake,ssh}`: built-in transports (`fake` is the test transport).
  - `internal/resources/<name>`: built-in resource providers (`cmd`, `fs`, `dnf`, `git`, `mise`, `user`, `system`, later `systemd`, `chezmoi`, `quadlet`).
  - `internal/inventory`: TOML inventory & declarative module loader/validator (Stage 5).
  - `internal/plugins`: stdio JSON-RPC external plugin discovery & client proxies (Stage 6).
  - `internal/ui`, `internal/cli`, `cmd/mirolu`: table/diff/JSON rendering and Cobra CLI.

Do not add speculative concepts (`Tool`, `DriverKind`, `Spec any`, `Playbook`, `Role`, `Handler`, adapter "slots"). Add capabilities only when a real stage requires them.

## 2. Planning & Tracking (Linear — Source of Truth)

All stages, tasks, checklists, architecture docs, and decisions live in **Linear**:
- **Team**: `Mirolu` (`MRL`)
- **Project**: `Mirolu` (`P-MRL-4`)
- **Milestones**: one per Stage (`Stage 3` → `Stage 10` + `Backlog`)
- **Project Documents**:
  - `Architecture & Technical Contracts` (`ea917fe5d9f7`)
  - `Decisions & Taste Checkpoints` (`10a08b8e96e8`)

### Agent Linear Workflow
1. **Read before coding**: query the `Mirolu` team/project in Linear (`list_milestones`, `list_issues`, `get_issue`, `list_documents`, `get_document`) to see the active stage, task checklist, and any Taste Checkpoints (`T-*`) or Decisions (`DEC-*`).
2. **Use Linear ticket tags (`MRL-<N>`) everywhere**: include the issue identifier (e.g. `MRL-2`) in branch names (prefer Linear's `gitBranchName` or `mrl-<N>-<slug>`), commit messages (`MRL-2: ...`), and PR titles/descriptions so GitHub and Linear stay linked automatically.
3. **One issue at a time**: move the issue to `In Progress` when starting, check off `- [x]` checklist items via `save_issue` (`patch`) as you complete them, move to `In Review` for user review, and mark `Done` once merged to `main`.
4. **Never advance a stage** until every issue in the current stage milestone is `Done` and all verification gates exit `0`.
5. **Keep Linear docs in sync**: if a task changes a contract, package boundary, or decision, update the corresponding Linear project document in the same turn.

## 3. Boundaries & Forbidden Patterns

Enforced by `depguard`/`forbidigo` in `.golangci.yml`:
- `pkg/core`: `$gostd` only.
- `pkg/plugin`, `internal/registry`, `internal/transports/...`, `internal/resources/...`: `pkg/core` only.
- `internal/resources/...`: **no `os/exec`**; always go through `core.Transport`. Never interpolate untrusted values into shell scripts; use argv.
- `internal/engine`, `internal/inventory`: `pkg/core` + `internal/registry` only (never import built-in transports or resources directly).
- `internal/plugins`: `pkg/core`, `pkg/plugin`, `internal/registry`.
- `internal/ui`: `pkg/core`, `internal/engine`.
- `internal/cli`: `pkg/core`, `internal/*`.
- Forbidden: `gopkg.in/yaml.v3`, `charmbracelet/lipgloss` v1, direct `getsops/sops` import, Go stdlib `plugin` (`.so`), `io/ioutil`, `crypto/md5`, `http.DefaultClient`, `ssh.InsecureIgnoreHostKey`, raw `x/crypto/ssh/knownhosts`, and `fmt.Print*` outside `internal/cli`/`internal/ui`.

## 4. Working Cadence

- **Minimal proof of concept**: build only what the current issue requires. No speculative fields, helpers, or enums.
- **Ask, don't guess**: stop at every `T-*` Taste Checkpoint and `DEC-*` open decision in Linear's `Decisions & Taste Checkpoints` document.
- **Tests with code**: every behavior change ships with unit tests using `internal/transports/fake`.
- **Trunk-based**: short-lived branch per ticket tagged with its Linear ID (`mrl-<N>-<slug>` or Linear's `gitBranchName`), commit messages prefixed with `MRL-<N>: ...`, merged to `main` when green.
- **Legacy configs** from `../dot_uchi` are migrated incrementally from Stage 7 onward, item by item with the user. Never bulk-import.

## 5. Toolchain

Defined in `mise.toml` (`go 1.27.4`, `golangci-lint`, `gitleaks`):
- `mise run build`: static `CGO_ENABLED=0` build of `mirolu`
- `mise run test`: `go test -race -count=1 ./...`
- `mise run lint` / `fmt`: `golangci-lint run` / `fmt`
- `mise run secret-scan`: gitleaks on the working tree and history
- `mise run verify`: lint + test + build + secret-scan
- `mise run demo`: Fedora 45 Podman demo **as a non-root user with sudo** (`plan` → `apply --yes` → `plan --exit-code`)

## 6. Security & Fedora Guardrails

- **Never read, edit, print or commit** `.env*`, `*.key`, `secrets/*.dec.*`, or `~/.ssh/**`.
- **No plaintext secret persistence**: `Sensitive` changes never show diffs or content in UI, JSON, logs, errors, or `MachineState`.
- **SELinux-safe writes**: temp file in the target directory (never `mv` from `/tmp`), then `restorecon -F`.
- **Sudo**: `sudo -v` once on TTY before apply when sudo resources exist; `sudo -n` per transport call; mirolu itself runs as the normal user.
- **Fedora**: DNF5 syntax only; Tailscale `>= 1.104.4`; rootless user services via `systemctl --user` with `XDG_RUNTIME_DIR` (never `sudo systemctl --user`) + `loginctl enable-linger`; Snapper via `libdnf5-plugin-actions` (Btrfs only); Quadlets on `proxy.network` with `:z`/`:Z` labels + `quadlet -dryrun`.

## Agent skills

### Issue tracker

Issues and specs live in Linear (team `Mirolu` / `MRL`, project `Mirolu` / `P-MRL-4`) via the Linear MCP server. See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-role vocabulary (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context layout (`GLOSSARY.md` and `docs/adr/` at the repo root). See `docs/agents/domain.md`.
