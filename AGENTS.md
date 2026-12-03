# AGENTS.md — Mirolu Engineering & Agent Guidelines

## 1. What Mirolu Is

Mirolu is a **standalone Go 1.27.4 binary** for declarative infrastructure automation on Fedora 44/45. This public repository (`github.com/yankli0/mirolu`) ships strictly the generic CLI, DAG engine, registry, built-in `Transport`s (`local`, `ssh`), built-in `Resource`s, pure-Go `age` decryption, and `examples/` with placeholder fixtures. Personal fleet inventory, secrets, and dotfiles live in a **separate private sibling config repo**. **Never commit personal hostnames, emails, SSH keys, or dotfiles to this repo.**

### Locked v1 Package Tree (Flat by Default)

Create a subpackage only to isolate a distinct third-party dependency or adapter family (`decoders/*`, `transports/*`).

```text
cmd/mirolu/               # thin main.go entrypoint only
pkg/core/                 # pure domain contracts ($gostd only)
internal/
  cli/                    # flat (cli.go, sudo.go, cli_test.go)
  decoders/
    json/                 # encoding/json/v2 FormatDecoder
    toml/                 # go-toml/v2 FormatDecoder
  engine/                 # flat (dag.go, engine.go, plan.go, state.go, tests)
  inventory/              # flat (declarative nodes/ + modules/ Loader, text/template)
  registry/               # flat (RegisterResource / RegisterTransport / RegisterDecoder)
  resources/              # flat: one <family>.go + <family>_test.go per resource family
  secrets/                # flat (pure-Go filippo.io/age + explicit agessh)
  transports/
    fake/                 # test-only Transport (allowed only in *_test.go)
    local/                # local OS Transport
    posix/                # shared privileged POSIX & SELinux file ops (local + ssh)
    ssh/                  # pure-Go SSH + SFTP Transport (strict known_hosts)
  ui/                     # flat (render.go + testdata/)
examples/demo/            # generic declarative TOML demo + Containerfile
docs/
  adr/                    # settled Architecture Decision Records (0001–0005)
  agents/                 # agent skill & tracker docs
```

### Anti-Drift Guardrails

- **Canonical vocabulary**: Follow `GLOSSARY.md` strictly (`Node`, `Transport`, `Resource`, `Module`, `Change`, `Plan`, `Trigger`, `MachineState`, `Orphan`, `Facts`, `Inventory`, `Decoder`, `Secret`).
- **No speculative abstractions**: Do not introduce an interface/seam for a single adapter. Do not add v2 concepts (`pkg/plugin`, `internal/plugins`, `Tool`, `ResourceProvider`, `ActionPending`, runtime `Facts` probing, `sops`, external vaults, resource destroy/prune, remote Git modules).
- **No grab-bag packages**: Never create `util`, `common`, or `helpers` packages.
- **One `<family>.go` + `<family>_test.go` pair** per resource family in `internal/resources/`.

## 2. Planning & Tracking (Git + Linear)

Authoritative technical contracts live in git (`AGENTS.md`, `GLOSSARY.md`, `.golangci.yml`, `docs/adr/0001`–`0005`). Implementation tickets and milestones live in **Linear** (team `Mirolu` / `MRL`, project `Mirolu` / `P-MRL-4`; see `docs/agents/issue-tracker.md`).

### Agent Linear Workflow
1. **Read before coding**: read the target Linear issue (`get_issue`) and its referenced ADRs in `docs/adr/`.
2. **Use Linear ticket tags (`MRL-<N>`) everywhere**: include the issue ID in branch names (`mrl-<N>-<slug>`), commit messages (`MRL-<N>: ...`), and PR titles/descriptions.
3. **One issue at a time**: move the issue to `In Progress` when starting, check off `- [x]` acceptance criteria via `save_issue`, move to `In Review` when ready for user review, and mark `Done` once merged to `main`.

## 3. Enforced Seam Matrix (`.golangci.yml` `list-mode: strict`)

Every package seam is strictly allow-listed in `.golangci.yml`:
- `pkg/core`: `$gostd` only.
- `internal/resources` (prod): `$gostd` (no `os/exec`) + `pkg/core`. (`*_test.go` may also import `internal/transports/fake`.)
- `internal/decoders/{json,toml}`, `internal/transports/{posix,fake,local,ssh}`, `internal/secrets`: isolated third-party dependencies only.
- `internal/engine`, `internal/inventory`: `pkg/core` + `internal/registry` (plus `internal/secrets` in `internal/inventory`; never import concrete resources or prod transports).
- `internal/ui`: `pkg/core`, `internal/engine`, `charm.land/lipgloss/v2`, `go-udiff`.
- `internal/cli`: `pkg/core`, `internal/*` (never `internal/transports/fake` in prod), `spf13/cobra`.
- `cmd/mirolu`: `$gostd`, `internal/cli`.
- Forbidden everywhere: `io/ioutil`, `crypto/md5`, `gopkg.in/yaml.v3`, `charmbracelet/lipgloss` v1, direct `getsops/sops`, `http.DefaultClient`, `ssh.InsecureIgnoreHostKey`, raw `x/crypto/ssh/knownhosts`, and `fmt.Print*` outside `cmd/mirolu`/`internal/cli`/`internal/ui`.

## 4. Toolchain & Verification Gates

Defined in `mise.toml` (`go 1.27.4`, `golangci-lint`, `gitleaks`):
- `mise run verify` (`lint` + `test` + `build` + `secret-scan`) — **mandatory on every ticket**.
- `mise run demo` (non-root Fedora 45 Podman container: `plan` → `apply --yes` → `plan --exit-code` + `status`) — **mandatory whenever CLI, inventory, engine, or resource behavior changes**.

## 5. Security & Fedora Guardrails

- **Never read, edit, print, or commit** `.env*`, `*.key`, `*.age.key`, `secrets/*.dec.*`, or `~/.ssh/**`.
- **Zero plaintext secret leakage**: `Sensitive` changes self-redact in `core.Change` (`Redact()` + `MarshalJSON`), `core.CheckFile`, `Engine`, UI, JSON, logs, errors, and on-node `MachineState`.
- **SELinux-safe writes**: temp file in target directory (never `mv` from `/tmp`), then `restorecon -F`.
- **Sudo**: `sudo -v` once on TTY before apply when sudo resources exist; `sudo -n` per transport call; mirolu itself runs as the normal user.
- **Fedora**: DNF5 syntax only; rootless user services via `systemctl --user` with `XDG_RUNTIME_DIR` (never `sudo systemctl --user`) + `loginctl enable-linger`; Quadlets with `:z`/`:Z` labels + `quadlet -dryrun`.

## Agent Skills

- **Issue tracker**: Linear (`Mirolu` / `MRL`). See `docs/agents/issue-tracker.md`.
- **Triage labels**: Five-role vocabulary. See `docs/agents/triage-labels.md`.
- **Domain docs**: `GLOSSARY.md` + `docs/adr/`. See `docs/agents/domain.md`.
