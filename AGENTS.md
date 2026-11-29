# AGENTS.md — Mirolu Engineering & Agent Guidelines

## 1. What Mirolu Is

Mirolu is a **Go 1.27.4 framework** for declarative, single-binary infrastructure automation on Fedora 44/45. This repo holds the framework (engine, contracts, transports, resources, CLI) plus `examples/demo`. Personal fleet config (`brisingamen`, `glaipnir`, `geko`) lives in a **separate config repo** that imports the framework and calls `cli.Main`. Never add personal data (names, emails, hostnames, dotfiles) to this repo.

Four core concepts, defined in `core` (see [docs/plan/ARCHITECTURE.md](docs/plan/ARCHITECTURE.md)):
1. **Transport**: shell (`Run`) and file (`Stat`, `ReadFile`, `WriteFile`, `Symlink`) primitives, each with optional sudo, plus `Close`.
2. **Resource**: idempotent unit (`ID`, `Requires`, `Check`, `Apply(change)`), optionally `Provides`/`Needs` for automatic dependencies. Built-ins live in `resources/<name>`.
3. **Module**: `{Name, Build(Node) []Resource}`.
4. **Node**: `{Name, Transport, Modules}` plus engine-probed minimal `Facts` (`Hostname`, `User`, `Home`).

Do not add concepts (`Tool`, `DriverKind`, `Spec any`, `Playbook`, `Role`, `Handler`, adapter "slots", DSLs). Add capabilities only when a real stage needs them.

> Stages 3–6 move the current code (`pkg/core`, `pkg/tools`, `Tool` interface) to this model step by step. Until a task lands, the code may still use the old names; follow [docs/plan/STAGES.md](docs/plan/STAGES.md).

## 2. Boundaries & Forbidden Patterns

Enforced by `depguard`/`forbidigo` in `.golangci.yml`:
- `core`: `$gostd` only.
- `transport`, `resources/...`, `coretest`, `internal/engine`, `internal/ui`: `core` only.
- `resources/...`: **no `os/exec`**; always go through `core.Transport`. Never interpolate values into shell scripts; use argv.
- `cli`: may use `core`, `transport` and `internal/*`.
- Forbidden: `gopkg.in/yaml.v3`, `charmbracelet/lipgloss` v1, direct `getsops/sops` import, `io/ioutil`, `crypto/md5`, `http.DefaultClient`, `ssh.InsecureIgnoreHostKey`, raw `x/crypto/ssh/knownhosts`, and `fmt.Print*` outside `cli`/`internal/ui`.

## 3. Working Cadence

- **Minimal proof of concept**: build only what the current sub-step needs. No speculative fields, helpers or enums.
- **One task at a time** from [docs/plan/STAGES.md](docs/plan/STAGES.md); pause for user confirmation before the next one.
- **Ask, don't guess**: stop at every `T-*` checkpoint and `DEC-*` decision in [docs/plan/DECISIONS.md](docs/plan/DECISIONS.md), and flag any plan item that looks obsolete or misaligned.
- **Green gates**: never start Stage N+1 before Stage N's Definition of Done passes.
- **Tests with code**: every behaviour change ships with tests (use `coretest.FakeTransport`).
- **Trunk-based**: short-lived branch per task `stage<N>/<N.M>-<slug>`, merged to `main` when green.
- **Docs stay local**: `docs/` is git-ignored (`.git/info/exclude`); never commit it, but keep it updated alongside code changes.
- **Legacy configs** from `../dot_uchi` are migrated incrementally from Stage 7 onward, item by item with the user. Never bulk-import.

## 4. Toolchain

Defined in `mise.toml` (`go 1.27.4`, `golangci-lint`, `gitleaks`):
- `mise run build` / `install`: static `CGO_ENABLED=0` build of the demo binary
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
