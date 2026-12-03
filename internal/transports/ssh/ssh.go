// Package ssh provides the built-in pure-Go SSH + SFTP core.Transport implementation.
package ssh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"github.com/skeema/knownhosts"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/yankli0/mirolu/internal/transports/posix"
	"github.com/yankli0/mirolu/pkg/core"
)

const (
	defaultPort        = 22
	defaultDialTimeout = 15 * time.Second
)

// Config holds the declarative connection parameters for an SSH Transport.
type Config struct {
	Host         string `json:"host"`
	Port         int    `json:"port,omitempty"`
	User         string `json:"user"`
	IdentityFile string `json:"identity_file,omitempty"`
	KnownHosts   string `json:"known_hosts,omitempty"`
}

// Transport executes command and file operations on a remote Node over pure-Go SSH + SFTP.
type Transport struct {
	user      string
	client    *gossh.Client
	sftp      *sftp.Client
	agentConn io.Closer
}

// Open decodes cfg into Config and establishes a new SSH + SFTP Transport.
func Open(ctx context.Context, cfg map[string]any) (core.Transport, error) {
	var c Config
	if err := core.DecodeMap(cfg, &c); err != nil {
		return nil, fmt.Errorf("ssh transport config: %w", err)
	}
	return Dial(ctx, c)
}

// Dial validates cfg, loads strict known_hosts, authenticates via SSH_AUTH_SOCK
// (falling back to identity_file), and opens an SSH + SFTP connection.
func Dial(ctx context.Context, cfg Config) (*Transport, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, fmt.Errorf("ssh transport: host is required")
	}
	if strings.TrimSpace(cfg.User) == "" {
		return nil, fmt.Errorf("ssh transport: user is required")
	}
	if cfg.Port == 0 {
		cfg.Port = defaultPort
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("ssh transport: invalid port %d", cfg.Port)
	}

	knownHostsPath := cfg.KnownHosts
	if knownHostsPath == "" {
		knownHostsPath = "~/.ssh/known_hosts"
	}
	knownHostsPath, err := expandTilde(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("ssh transport: resolve known_hosts: %w", err)
	}
	khDB, err := knownhosts.NewDB(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("ssh transport: load known_hosts %q: %w", knownHostsPath, err)
	}

	authMethods, agentConn, err := buildAuthMethods(ctx, cfg.IdentityFile)
	if err != nil {
		return nil, err
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	clientCfg := &gossh.ClientConfig{
		User:              cfg.User,
		Auth:              authMethods,
		HostKeyCallback:   khDB.HostKeyCallback(),
		HostKeyAlgorithms: khDB.HostKeyAlgorithms(addr),
		Timeout:           defaultDialTimeout,
	}

	dialer := &net.Dialer{Timeout: defaultDialTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		closeQuietly(agentConn)
		return nil, fmt.Errorf("ssh transport: dial %s: %w", addr, err)
	}

	sshConn, chans, reqs, err := gossh.NewClientConn(rawConn, addr, clientCfg)
	if err != nil {
		_ = rawConn.Close()
		closeQuietly(agentConn)
		return nil, fmt.Errorf("ssh transport: handshake %s: %w", addr, err)
	}

	sshClient := gossh.NewClient(sshConn, chans, reqs)
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		_ = sshClient.Close()
		closeQuietly(agentConn)
		return nil, fmt.Errorf("ssh transport: start sftp %s: %w", addr, err)
	}

	return &Transport{
		user:      cfg.User,
		client:    sshClient,
		sftp:      sftpClient,
		agentConn: agentConn,
	}, nil
}

// Close terminates the SFTP session, SSH connection, and any SSH agent socket.
func (t *Transport) Close() error {
	var errs []error
	if t.sftp != nil {
		errs = append(errs, t.sftp.Close())
	}
	if t.client != nil {
		errs = append(errs, t.client.Close())
	}
	if t.agentConn != nil {
		errs = append(errs, t.agentConn.Close())
	}
	return errors.Join(errs...)
}

func (t *Transport) useSudo(sudo bool) bool {
	return sudo && t.user != "root"
}

// Run executes cmd on the remote Node with POSIX single-quoted arguments and env.
func (t *Transport) Run(ctx context.Context, cmd core.Cmd) (core.CmdResult, error) {
	return t.runCmd(ctx, cmd, nil)
}

func (t *Transport) runCmd(ctx context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
	sess, err := t.client.NewSession()
	if err != nil {
		return core.CmdResult{ExitCode: -1}, fmt.Errorf("ssh session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	if stdin != nil {
		sess.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	cmdline := buildCommandLine(cmd, t.useSudo(cmd.Sudo))

	var runErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runErr = sess.Run(cmdline)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		_ = sess.Signal(gossh.SIGKILL)
		_ = sess.Close()
		<-done
		return core.CmdResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: -1}, ctx.Err()
	}

	res := core.CmdResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if runErr == nil {
		return res, nil
	}
	res.ExitCode = -1
	if exitErr, ok := errors.AsType[*gossh.ExitError](runErr); ok {
		res.ExitCode = exitErr.ExitStatus()
	}
	return res, runErr
}

// Stat inspects remotePath via SFTP Lstat, falling back to posix.SudoStat on permission error.
func (t *Transport) Stat(ctx context.Context, remotePath string, sudo bool) (core.FileInfo, error) {
	info, err := t.sftp.Lstat(remotePath)
	if errors.Is(err, fs.ErrNotExist) {
		return core.FileInfo{}, nil
	}
	if err != nil {
		if t.useSudo(sudo) && isPermissionErr(err) {
			return posix.SudoStat(ctx, t.runCmd, remotePath)
		}
		return core.FileInfo{}, err
	}

	fi := core.FileInfo{
		Mode:      info.Mode(),
		Exists:    true,
		IsSymlink: info.Mode()&fs.ModeSymlink != 0,
	}
	if !fi.IsSymlink {
		return fi, nil
	}

	fi.LinkTarget, err = t.sftp.ReadLink(remotePath)
	if err == nil {
		return fi, nil
	}
	if t.useSudo(sudo) && isPermissionErr(err) {
		fi.LinkTarget, err = posix.SudoReadlink(ctx, t.runCmd, remotePath)
		return fi, err
	}
	return core.FileInfo{}, err
}

// ReadFile reads remotePath via SFTP, falling back to posix.SudoReadFile on permission error.
func (t *Transport) ReadFile(ctx context.Context, remotePath string, sudo bool) ([]byte, error) {
	f, err := t.sftp.Open(remotePath)
	if err != nil {
		if t.useSudo(sudo) && isPermissionErr(err) {
			return posix.SudoReadFile(ctx, t.runCmd, remotePath)
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// WriteFile writes data atomically to remotePath and restores SELinux labels.
func (t *Transport) WriteFile(ctx context.Context, remotePath string, data []byte, mode fs.FileMode, sudo bool) (err error) {
	if mode == 0 {
		mode = 0o644
	}
	if t.useSudo(sudo) {
		return posix.SudoWriteFile(ctx, t.runCmd, remotePath, data, mode)
	}

	dir := pathpkg.Dir(remotePath)
	if err := t.sftp.MkdirAll(dir); err != nil {
		return err
	}

	tmpPath, err := randomTempPath(dir)
	if err != nil {
		return err
	}
	f, err := t.sftp.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = t.sftp.Remove(tmpPath)
		}
	}()

	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Chmod(mode.Perm()); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = t.sftp.PosixRename(tmpPath, remotePath); err != nil {
		return err
	}
	return posix.Restorecon(ctx, t.runCmd, remotePath, false)
}

// MkdirAll ensures remote directory dirPath exists with perm and restores SELinux labels.
func (t *Transport) MkdirAll(ctx context.Context, dirPath string, perm fs.FileMode, sudo bool) error {
	if perm == 0 {
		perm = 0o755
	}
	if t.useSudo(sudo) {
		return posix.SudoMkdirAll(ctx, t.runCmd, dirPath, perm)
	}
	if err := t.sftp.MkdirAll(dirPath); err != nil {
		return err
	}
	if err := t.sftp.Chmod(dirPath, perm.Perm()); err != nil {
		return err
	}
	return posix.Restorecon(ctx, t.runCmd, dirPath, false)
}

// Symlink points link to target on the remote Node, replacing any existing entry.
func (t *Transport) Symlink(ctx context.Context, target, link string, sudo bool) error {
	if t.useSudo(sudo) {
		return posix.SudoSymlink(ctx, t.runCmd, target, link)
	}
	if err := t.sftp.MkdirAll(pathpkg.Dir(link)); err != nil {
		return err
	}
	if err := t.sftp.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := t.sftp.Symlink(target, link); err != nil {
		return err
	}
	return posix.Restorecon(ctx, t.runCmd, link, false)
}

func buildCommandLine(cmd core.Cmd, useSudo bool) string {
	parts := make([]string, 0, len(cmd.Args)+len(cmd.Env)+5)
	if useSudo {
		parts = append(parts, "sudo", "-n", "--")
	}
	if len(cmd.Env) > 0 {
		parts = append(parts, "env")
		for _, k := range slices.Sorted(maps.Keys(cmd.Env)) {
			parts = append(parts, posix.ShellQuote(k+"="+cmd.Env[k]))
		}
	}
	parts = append(parts, posix.ShellQuote(cmd.Name))
	for _, arg := range cmd.Args {
		parts = append(parts, posix.ShellQuote(arg))
	}
	return strings.Join(parts, " ")
}

func buildAuthMethods(ctx context.Context, identityFile string) ([]gossh.AuthMethod, io.Closer, error) {
	var methods []gossh.AuthMethod
	var agentConn io.Closer
	var agentErr error

	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		conn, err := dialer.DialContext(ctx, "unix", sock)
		if err == nil {
			agentConn = conn
			methods = append(methods, gossh.PublicKeysCallback(agent.NewClient(conn).Signers))
		} else {
			agentErr = err
		}
	}

	if identityFile != "" {
		keyPath, err := expandTilde(identityFile)
		if err != nil {
			closeQuietly(agentConn)
			return nil, nil, fmt.Errorf("ssh transport: resolve identity_file: %w", err)
		}
		// #nosec G304 -- identity_file is explicitly configured by the user for SSH auth.
		keyData, err := os.ReadFile(keyPath)
		if err != nil {
			closeQuietly(agentConn)
			return nil, nil, fmt.Errorf("ssh transport: read identity_file %q: %w", keyPath, err)
		}
		signer, err := gossh.ParsePrivateKey(keyData)
		if err != nil {
			closeQuietly(agentConn)
			return nil, nil, fmt.Errorf("ssh transport: parse identity_file %q: %w", keyPath, err)
		}
		methods = append(methods, gossh.PublicKeys(signer))
	}

	if len(methods) == 0 {
		if agentErr != nil {
			return nil, nil, fmt.Errorf("ssh transport: connect SSH_AUTH_SOCK: %w (and no identity_file configured)", agentErr)
		}
		return nil, nil, fmt.Errorf("ssh transport: no authentication method available (set SSH_AUTH_SOCK or identity_file)")
	}
	return methods, agentConn, nil
}

func expandTilde(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

func isPermissionErr(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, sftp.ErrSSHFxPermissionDenied)
}

func randomTempPath(dir string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return pathpkg.Join(dir, ".mirolu-"+hex.EncodeToString(b[:])), nil
}

func closeQuietly(c io.Closer) {
	if c != nil {
		_ = c.Close()
	}
}
