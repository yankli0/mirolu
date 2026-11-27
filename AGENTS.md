# AGENTS.md — Mirolu Engineering & Agent Guidelines

## 1. Overview & Four Core Concepts

Mirolu is a single-binary personal infrastructure automation framework written in **Go 1.27.4** for a three-node Fedora 44/45 Linux fleet (`brisingamen`, `glaipnir`, `geko`).

Everything compiles declaratively from a minimal public contract layer in `pkg/core`:
1. **Transport** (`pkg/core.Transport`, built-ins in `pkg/transport/`): Two low-level primitives — **Shell** (`Run` with `Sudo`) and **Files** (`Stat`, `ReadFile`, `WriteFile`, `Symlink` with `Sudo` + `restorecon`) plus `Close`. Any built-in or custom `core.Transport` plugs directly into `Node.Transport`.
2. **Tool** (`pkg/tools/<name>`): Universal wrapper for one real system tool (`fs`, `dnf`, `shell`, later `mise`, `systemctl`, etc.) built strictly on `pkg/core.Transport` (no direct `os/exec`), supporting `Available`/`Ensure` and exposing typed `Resource` operations.
3. **Resource**: Atomic idempotent unit (`ID`, `Tool`, `Requires`, `Check`, `Apply`) backed by a Tool.
4. **Module** (`modules/<name>/module.go`): Self-contained declarative group of `Resource`s (with `module.go` as the root entrypoint merging per-feature files, plus its own `files/` if needed) at the repo root alongside `inventory/`.
5. **Node & Inventory** (`inventory/`): Target hosts declared one Go file per machine in the repo root (`Name`, `Home`, `Transport`, `Modules`).

Do not invent speculative layers (`DriverKind`, `Spec any`, `Playbook`, `Role`, `Handler`, custom DSLs) — add capabilities only when actually needed.

## 2. Package Boundaries & Forbidden Patterns

Import boundaries are enforced in `.golangci.yml` via `depguard` and `forbidigo`:
- `pkg/core`: `$gostd` only.
- `pkg/transport`, `internal/cli/ui`: `pkg/core` only.
- `pkg/tools/...`: `pkg/core` only (**no** `os/exec` — always go through `core.Transport`).
- `modules/...`: `pkg/core` and `pkg/tools/...` only (**no** `os/exec` or `database/sql`).
- `inventory`: `pkg/core`, `pkg/transport`, and `modules/...` only.
- `internal/engine`: `pkg/core` only (decoupled from specific transports and tools).
- `cmd/mirolu` & `internal/cli`: `pkg/core`, `internal/engine`, `internal/cli/ui`, and `inventory` only.
- **Forbidden libraries/calls**: `gopkg.in/yaml.v3` (use `go.yaml.in/yaml/v3`), direct `github.com/getsops/sops` (wrap `sops` CLI), `charmbracelet/lipgloss` v1 (use `charm.land/lipgloss/v2`), CGO SQLite (`mattn/go-sqlite3`, `ncruces/go-sqlite3`; use `modernc.org/sqlite`), `io/ioutil`, `crypto/md5`, `http.DefaultClient`, `ssh.InsecureIgnoreHostKey`, raw `x/crypto/ssh/knownhosts` (use `github.com/skeema/knownhosts`), and `fmt.Print*` outside `cmd/mirolu` and `internal/ui`.

## 3. Working Cadence & Plan Discipline

- **Minimum Proof-of-Concept first**: Build only the minimal, essential functionality needed for the current sub-step. Do **not** over-engineer, add speculative fields/helpers/enums, or implement full-blown functionality prematurely.
- **Interactive pace — never rush a whole stage**: Work strictly **one small atomic sub-step at a time** following [docs/plan/STAGES.md](docs/plan/STAGES.md), and **pause for user confirmation/feedback** before advancing to the next sub-step.
- **Surface misalignments & taste decisions early**: Before implementing a sub-step, check if anything in the plan/docs looks obsolete, redundant, or misaligned, and pause to ask the user—alongside every taste checkpoint (`T-01`–`T-09`) or open decision slot (`DEC-01`–`DEC-05`) in [docs/plan/DECISIONS.md](docs/plan/DECISIONS.md). Never guess user preferences.
- Never advance from Stage N to Stage N+1 until every Definition of Done check for Stage N exits `0`.
- Defer all legacy config migration from `../dot_uchi/archive_v2` and `../dot_uchi/archive` strictly until **Stage 10**.
- **Branch per stage & keep `docs/` local for now**: develop each stage on a dedicated branch off `main` named `stages/<N>-<slug>` (e.g. `stages/0-scaffold`, `stages/1-core-dag`); never commit stage work directly to `main`. Keep `docs/` excluded from git commits for now (locally ignored via `.git/info/exclude`).

## 4. Toolchain & Verification Commands

Tool versions and tasks are defined in `mise.toml` (`go 1.27.4`, `golangci-lint`, `gitleaks`):
- `mise run build`: static `CGO_ENABLED=0` binary build (`bin/mirolu`)
- `mise run install`: build and install `mirolu` to `~/.local/bin`
- `mise run test`: `go test -race -count=1 ./...`
- `mise run lint`: `golangci-lint run ./...`
- `mise run fmt`: `golangci-lint fmt ./...`
- `mise run secret-scan`: `gitleaks` directory and git history scan
- `mise run verify`: runs `lint`, `test`, `build`, and `secret-scan`
- `mise run demo`: runs live Fedora 45 Podman demo (`plan` → `apply --yes` → `plan --exit-code`)

## 5. Security & Fedora Guardrails

- **Never read, edit, print, or commit** `.env*`, `*.key`, `secrets/*.dec.*`, or `~/.ssh/**`.
- **Zero plaintext secret persistence**: never write secret values to SQLite (`ledger.db`), unified diffs, logs (`log/slog`), error strings, or systemd `Environment=`.
- **SELinux atomic writes**: write temp files in the target directory (never `mv` from `/tmp`) and run `restorecon -F`.
- **Fedora 44/45 rules**: use strictly **DNF5** syntax, enforce Tailscale `>= 1.104.4`, use `loginctl enable-linger` + `XDG_RUNTIME_DIR`/`DBUS_SESSION_BUS_ADDRESS` for rootless user services (never `sudo systemctl --user`), and attach Quadlet containers to `proxy.network` with `:z`/`:Z` volume labels.
