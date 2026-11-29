# AGENTS.md — Mirolu Engineering & Agent Guidelines

## 1. What Mirolu Is

Mirolu is a **Go 1.27.4 standalone binary** (`cmd/mirolu`) and minimal public SDK (`pkg/core`, later `pkg/plugin`) for declarative infrastructure automation on Fedora 44/45. Personal fleet config (`brisingamen`, `gleipnir`, `geko`) lives in a **separate TOML config repo** — never add personal data (names, emails, hostnames, dotfiles) to this repo.

Core contracts in `pkg/core` (see [docs/plan/ARCHITECTURE.md](docs/plan/ARCHITECTURE.md)):
1. **Transport**: shell (`Run`) and file (`Stat`, `ReadFile`, `WriteFile`, `Symlink`) primitives with per-call `sudo`, plus `Close` and `TransportFactory`.
2. **State**: `Facts`, `ResourceState`, `MachineState`, and `ResourceContext{Transport, Facts, PrevState}`.
3. **Resource**: idempotent unit (`ID`, `Type`, `Requires`, `Check(ctx, rc)`, `Apply(ctx, rc, ch) (ResourceState, error)`), optional `Provider`/`Needer`, grouped under `ResourceProvider` namespaces (`cmd`, `fs`, `dnf`, …).
4. **Module & Inventory**: `Module`, `Inventory`, `Manifest`, `NodeSpec`, `ResourceSpec` (TOML loader arrives in Stage 5).

Tool-only orchestration (`Registry`, `Plan`, DAG, transports, built-in resources, UI, CLI) lives under `internal/`. Do not add concepts (`Tool`, `DriverKind`, `Spec any`, `Playbook`, `Role`, `Handler`, adapter "slots", DSLs). Add capabilities only when a real stage needs them.

## 2. Boundaries & Forbidden Patterns

Enforced by `depguard`/`forbidigo` in `.golangci.yml`:
- `pkg/core`: `$gostd` only.
- `internal/registry`, `internal/transports/...`, `internal/resources/...`: `pkg/core` only.
- `internal/resources/...`: **no `os/exec`**; always go through `core.Transport`. Never interpolate values into shell scripts; use argv.
- `internal/engine`: `pkg/core` and `internal/registry`.
- `internal/ui`: `pkg/core` and `internal/engine`.
- `internal/cli`: `pkg/core` and `internal/*`.
- `cmd/mirolu`: `internal/cli` only.
- Forbidden: `gopkg.in/yaml.v3`, `charmbracelet/lipgloss` v1, direct `getsops/sops` import, `io/ioutil`, `crypto/md5`, `http.DefaultClient`, `ssh.InsecureIgnoreHostKey`, raw `x/crypto/ssh/knownhosts`, and `fmt.Print*` outside `cmd/mirolu`, `internal/cli`, and `internal/ui`.

## 3. Working Cadence

- **Minimal proof of concept**: build only what the current sub-step needs. No speculative fields, helpers or enums.
- **One stage branch, substage commits**: one branch per stage (`stages/<N>-<slug>`), with each substage (`N.M`) committed separately when green, merged to `main` when the stage is complete.
- **Ask, don't guess**: stop at every `T-*` checkpoint and `DEC-*` decision in [docs/plan/DECISIONS.md](docs/plan/DECISIONS.md), and flag any plan item that looks obsolete or misaligned.
- **Green gates**: never start Stage N+1 before Stage N's Definition of Done passes.
- **Tests with code**: every behaviour change ships with tests (use `internal/transports/fake`).
- **Docs stay local**: `docs/` is git-ignored (`.git/info/exclude`); never commit it, but keep it updated alongside code changes.
- **Legacy configs** from `../dot_uchi` are migrated incrementally from Stage 7 onward, item by item with the user. Never bulk-import.

## 4. Toolchain

Defined in `mise.toml` (`go 1.27.4`, `golangci-lint`, `gitleaks`):
- `mise run build` / `install`: static `CGO_ENABLED=0` build of `bin/mirolu`
- `mise run test`: `go test -race -count=1 ./...`
- `mise run lint` / `fmt`: `golangci-lint run` / `fmt`
- `mise run secret-scan`: gitleaks on the working tree and history
- `mise run verify`: lint + test + build + secret-scan
- `mise run demo`: Fedora 45 Podman demo **as a non-root user with sudo** (`plan` → `apply --yes` → `plan --exit-code`)

## 5. Security & Fedora Guardrails

- **Never read, edit, print or commit** `.env*`, `*.key`, `secrets/*.dec.*`, or `~/.ssh/**`.
- **No plaintext secret persistence**: sensitive changes never show diffs or content in UI, JSON, logs, errors or state files.
- **SELinux-safe writes**: temp file in the target directory (never `mv` from `/tmp`), then `restorecon -F`.
- **Sudo** per call via `sudo -n`; mirolu itself runs as the normal user.
- **Fedora**: DNF5 syntax only; Tailscale `>= 1.104.4`; rootless user services via `systemctl --user` with `XDG_RUNTIME_DIR` (never `sudo systemctl --user`) + `loginctl enable-linger`; Quadlets on `proxy.network` with `:z`/`:Z` labels.
