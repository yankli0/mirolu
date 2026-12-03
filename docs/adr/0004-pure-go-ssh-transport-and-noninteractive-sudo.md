# Pure-Go SSH Transport and Non-Interactive Remote Sudo

Mirolu v1 implements its built-in `ssh` **Transport** in pure Go (`golang.org/x/crypto/ssh`, `github.com/pkg/sftp`, and `github.com/skeema/knownhosts`) with explicit connection fields (`host`, `port`, `user`, optional `identity_file`, optional `known_hosts`), strict `known_hosts` host-key verification (fail closed, no insecure bypass flag), `SSH_AUTH_SOCK`-first authentication (with optional `identity_file` fallback and no password auth), and non-interactive `sudo -n` for privileged remote operations.

## Considered Options

- **Shelling out to the system `ssh` binary**: rejected because it couples tests and runtime behavior to host OpenSSH versions/flags, complicates atomic file transfer without SFTP, and makes deterministic in-process unit testing much harder.
- **Interactive remote `sudo` password prompting over SSH**: rejected in v1 to avoid PTY management, password handling over SSH channels, and duplicating `SudoPreAuther` complexity before a real need exists; remote **Nodes** requiring `sudo` over SSH use `NOPASSWD` sudoers or connect as `root`.
- **Optional `insecure_ignore_host_key` flag**: rejected to prevent accidental MITM bypasses in declarative configs.

## Consequences

- `internal/transports/ssh` can be unit-tested deterministically against an in-process Go SSH/SFTP test server under `go test -race`.
- Non-sudo `WriteFile` uses SFTP temp-file writes with `PosixRename` (atomic) + `restorecon -F`; sudo `WriteFile` streams via `sudo -n install -D -Z -m <mode> /dev/stdin <path>` + `restorecon -F`.
- Privileged POSIX file and SELinux operations (`sudoStat`, `sudoReadlink`, `sudoReadFile`, `sudoWriteFile`, `sudoSymlink`, `restorecon -F`) are shared between `internal/transports/local` and `internal/transports/ssh` via `internal/transports/posix` behind a command-runner seam so both transports share one unit-tested implementation.
- Every remote `Run` call must POSIX single-quote `Cmd.Name`, `Cmd.Args`, and `Cmd.Env` entries before passing the command string to an SSH exec session.
- `~/.ssh/config` features such as `ProxyJump` and host aliases are not automatically parsed in v1; connection parameters are declared explicitly in the **Node**'s `transport` block.
