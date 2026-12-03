# Pure-Go `age` Secrets and Post-Parse Sensitivity Tainting

Mirolu v1 encrypts **Secrets** at rest using pure-Go `age` (`filippo.io/age`, including explicit-only `agessh`) inside a flat `internal/secrets` package, decrypted lazily in memory on the controller during both `Plan` and `Apply`. Keyed secrets are declared explicitly per **Node** (`secrets = ["secrets/shared.toml.age", ...]`) and resolved via post-parse exact-value `secret://<dot.path>` references (alongside `.age` whole-file `source` paths on `fs.file`), allowing `internal/inventory` to automatically set `sensitive = true` on the exact consuming **Resource** before `Decoder.Decode`.

## Considered Options

- **`sops` CLI wrapper in v1**: rejected for v1 because it requires an external `sops` binary on `PATH` and shelling out via `os/exec`; deferred to v2 alongside external secret vaults behind `internal/secrets`'s `Decryptor`/`Store` seam.
- **Pre-parse `{{ secret "..." }}` `text/template` function**: rejected because pre-parse templating (ADR-0003) runs before TOML parsing, risking TOML syntax breakage from quotes/newlines in secret values and preventing exact per-**Resource** sensitivity tainting without tainting the entire **Module**.
- **Inline ciphertext strings (`age://...`) in plain TOML**: rejected to keep ciphertext in dedicated `.age` files and avoid bulky multiline armor blobs in **Module** definitions.
- **Skipping decryption during `Plan`**: rejected because `fs.file.Check` must compare desired bytes against the **Node**'s current file to report truthful `noop` vs `update` drift and preserve `mirolu plan --exit-code`.
- **Wrapping arbitrary `core.Resource` values to force sensitivity**: rejected because a Go wrapper struct breaks optional-interface type assertions (`core.Triggerable`, `core.Validatable`, `core.Notifier`, `core.SudoResource`) in `internal/engine`.

## Consequences

- `pkg/core` remains strictly `$gostd`-only, and the static `CGO_ENABLED=0` binary requires no external `age` or `sops` binary at runtime.
- Secret-free **Nodes** (such as `examples/demo/`) never require an `age` identity file to exist; **Nodes** that reference secrets fail fast at inventory load if the identity (`--identity` → `$MIROLU_AGE_IDENTITY` → `~/.config/mirolu/age.txt`) is missing or decryption fails.
- Only **Resource** types declaring `Sensitive bool` (`fs.file`, `cmd.run`, `quadlet.unit`, `systemd.unit`) accept `secret://` references; using a secret reference on an unsupported **Resource** fails fast during decoding.
- `Sensitive` `fs.file` resources default `mode` to `0600` and reject world-accessible modes (`mode & 0o007 != 0`) in `Validate()`.
- If `DecodeResource` or `Validate()` fails on a secret-tainted resource, `internal/inventory.Loader` redacts the underlying decode/validation error details so substituted secret values cannot leak before `Engine` runs.
- `core.CheckFile` never populates `Before`/`After` when `sensitive == true`, and `core.Change` enforces self-redaction via `Redact()` and `MarshalJSON` so every JSON writer inherits zero-leakage safety.
- Mirolu v1 ships no `mirolu secret` CLI subcommands; authors encrypt and manage `.age` files externally with standard `age` / `age-keygen`.
