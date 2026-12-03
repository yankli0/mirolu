package ssh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"github.com/skeema/knownhosts"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/yankli0/mirolu/pkg/core"
)

type testSSHServer struct {
	addr       string
	hostPubKey gossh.PublicKey
	clientKey  ed25519.PrivateKey
	keyFile    string
	knownHosts string

	mu    sync.Mutex
	execs []string
}

func (s *testSSHServer) recordedExecs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.execs))
	copy(out, s.execs)
	return out
}

func startTestSSHServer(t *testing.T) *testSSHServer {
	t.Helper()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := gossh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}

	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	sshClientPub, err := gossh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatalf("client pubkey: %v", err)
	}

	pemBlock, err := gossh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(pemBlock), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}

	serverCfg := &gossh.ServerConfig{
		PublicKeyCallback: func(_ gossh.ConnMetadata, key gossh.PublicKey) (*gossh.Permissions, error) {
			if bytes.Equal(key.Marshal(), sshClientPub.Marshal()) {
				return &gossh.Permissions{}, nil
			}
			return nil, errors.New("unauthorized public key")
		},
	}
	serverCfg.AddHostKey(hostSigner)

	lc := net.ListenConfig{}
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	addr := ln.Addr().String()
	khFile := filepath.Join(dir, "known_hosts")
	khLine := knownhosts.Line([]string{addr}, hostSigner.PublicKey()) + "\n"
	if err := os.WriteFile(khFile, []byte(khLine), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}

	srv := &testSSHServer{
		addr:       addr,
		hostPubKey: hostSigner.PublicKey(),
		clientKey:  clientPriv,
		keyFile:    keyFile,
		knownHosts: khFile,
	}

	ctx := t.Context()
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				srv.handleConn(ctx, conn, serverCfg)
			})
		}
	})

	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})

	return srv
}

func (s *testSSHServer) handleConn(ctx context.Context, netConn net.Conn, cfg *gossh.ServerConfig) {
	sshConn, chans, reqs, err := gossh.NewServerConn(netConn, cfg)
	if err != nil {
		_ = netConn.Close()
		return
	}
	defer func() { _ = sshConn.Close() }()

	go gossh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(gossh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ctx, ch, requests)
	}
}

func (s *testSSHServer) handleSession(ctx context.Context, ch gossh.Channel, reqs <-chan *gossh.Request) {
	defer func() { _ = ch.Close() }()

	for req := range reqs {
		switch req.Type {
		case "subsystem":
			if len(req.Payload) < 4 {
				_ = req.Reply(false, nil)
				continue
			}
			subsys := string(req.Payload[4:])
			if subsys != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			server, err := sftp.NewServer(ch)
			if err != nil {
				return
			}
			_ = server.Serve()
			return

		case "exec":
			if len(req.Payload) < 4 {
				_ = req.Reply(false, nil)
				continue
			}
			cmdline := string(req.Payload[4:])
			s.mu.Lock()
			s.execs = append(s.execs, cmdline)
			s.mu.Unlock()
			_ = req.Reply(true, nil)

			// Strip `sudo -n -- ` in-process so privileged POSIX command paths can be
			// exercised end-to-end without requiring real root or sudoers in tests.
			execLine := strings.TrimPrefix(cmdline, "sudo -n -- ")
			// #nosec G204 -- test SSH server intentionally executes test commands.
			proc := exec.CommandContext(ctx, "sh", "-c", execLine)
			proc.Stdin = ch
			proc.Stdout = ch
			proc.Stderr = ch.Stderr()

			exitCode := uint32(0)
			if err := proc.Run(); err != nil {
				exitCode = 1
				if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
					// #nosec G115 -- POSIX exit codes are 0..255.
					exitCode = uint32(exitErr.ExitCode())
				}
			}
			var status [4]byte
			binary.BigEndian.PutUint32(status[:], exitCode)
			_, _ = ch.SendRequest("exit-status", false, status[:])
			return

		default:
			_ = req.Reply(false, nil)
		}
	}
}

func splitHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split host/port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return host, port
}

func TestSSHTransportFullContract(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	srv := startTestSSHServer(t)
	host, port := splitHostPort(t, srv.addr)

	tr, err := Dial(t.Context(), Config{
		Host:         host,
		Port:         port,
		User:         "alice",
		IdentityFile: srv.keyFile,
		KnownHosts:   srv.knownHosts,
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	// 1. Run with Env and quoting.
	res, err := tr.Run(t.Context(), core.Cmd{
		Name: "sh",
		Args: []string{"-c", `printf "%s|%s" "$MIROLU_VAR" "$1"`, "_", "it's ok"},
		Env:  map[string]string{"MIROLU_VAR": "val with spaces"},
	})
	if err != nil {
		t.Fatalf("Run: %v (stderr=%q)", err, res.Stderr)
	}
	if string(res.Stdout) != "val with spaces|it's ok" {
		t.Fatalf("Run stdout = %q, want %q", res.Stdout, "val with spaces|it's ok")
	}

	// 2. Non-zero exit code.
	res, err = tr.Run(t.Context(), core.Cmd{Name: "sh", Args: []string{"-c", "exit 42"}})
	if err == nil || res.ExitCode != 42 {
		t.Fatalf("expected exit code 42, got code=%d err=%v", res.ExitCode, err)
	}

	// 3. Non-sudo WriteFile, Stat, ReadFile, MkdirAll, Symlink over SFTP.
	workDir := t.TempDir()
	filePath := filepath.Join(workDir, "nested", "hello.txt")

	info, err := tr.Stat(t.Context(), filePath, false)
	if err != nil || info.Exists {
		t.Fatalf("expected missing file, got info=%+v err=%v", info, err)
	}

	want := []byte("ssh-sftp-content\n")
	if err := tr.WriteFile(t.Context(), filePath, want, 0o600, false); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	info, err = tr.Stat(t.Context(), filePath, false)
	if err != nil || !info.Exists || info.IsSymlink || info.Mode.Perm() != 0o600 {
		t.Fatalf("unexpected Stat: info=%+v err=%v", info, err)
	}
	got, err := tr.ReadFile(t.Context(), filePath, false)
	if err != nil || string(got) != string(want) {
		t.Fatalf("ReadFile = (%q, %v), want %q", got, err, want)
	}

	dirPath := filepath.Join(workDir, "a", "b")
	if err := tr.MkdirAll(t.Context(), dirPath, 0o700, false); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	dirInfo, err := tr.Stat(t.Context(), dirPath, false)
	if err != nil || !dirInfo.Exists || !dirInfo.Mode.IsDir() || dirInfo.Mode.Perm() != 0o700 {
		t.Fatalf("unexpected dir Stat: %+v err=%v", dirInfo, err)
	}

	linkPath := filepath.Join(workDir, "links", "current")
	if err := tr.Symlink(t.Context(), filePath, linkPath, false); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	linkInfo, err := tr.Stat(t.Context(), linkPath, false)
	if err != nil || !linkInfo.Exists || !linkInfo.IsSymlink || linkInfo.LinkTarget != filePath {
		t.Fatalf("unexpected symlink Stat: %+v err=%v", linkInfo, err)
	}

	// 4. Sudo operations use `sudo -n --` and delegate to internal/transports/posix.
	sudoFile := filepath.Join(workDir, "sudo", "conf.toml")
	if err := tr.WriteFile(t.Context(), sudoFile, []byte("sudo-data"), 0o640, true); err != nil {
		t.Fatalf("sudo WriteFile: %v", err)
	}
	gotSudo, err := tr.ReadFile(t.Context(), sudoFile, false)
	if err != nil || string(gotSudo) != "sudo-data" {
		t.Fatalf("read back sudo file = (%q, %v), want sudo-data", gotSudo, err)
	}

	sudoDir := filepath.Join(workDir, "sudo-dir", "sub")
	if err := tr.MkdirAll(t.Context(), sudoDir, 0o750, true); err != nil {
		t.Fatalf("sudo MkdirAll: %v", err)
	}
	sudoLink := filepath.Join(workDir, "sudo-links", "item")
	if err := tr.Symlink(t.Context(), sudoFile, sudoLink, true); err != nil {
		t.Fatalf("sudo Symlink: %v", err)
	}

	execs := srv.recordedExecs()
	var sawSudoInstall bool
	for _, e := range execs {
		if strings.HasPrefix(e, "sudo -n -- 'install' '-D' '-Z'") {
			sawSudoInstall = true
			break
		}
	}
	if !sawSudoInstall {
		t.Fatalf("expected sudo -n -- 'install' '-D' '-Z' exec, got: %v", execs)
	}
}

func TestSSHTransportRootSkipsSudoPrefix(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	srv := startTestSSHServer(t)
	host, port := splitHostPort(t, srv.addr)

	tr, err := Dial(t.Context(), Config{
		Host:         host,
		Port:         port,
		User:         "root",
		IdentityFile: srv.keyFile,
		KnownHosts:   srv.knownHosts,
	})
	if err != nil {
		t.Fatalf("Dial as root: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	if _, err := tr.Run(t.Context(), core.Cmd{Name: "true", Sudo: true}); err != nil {
		t.Fatalf("Run as root: %v", err)
	}
	for _, e := range srv.recordedExecs() {
		if strings.HasPrefix(e, "sudo -n") {
			t.Fatalf("root user must not prepend sudo -n, got: %q", e)
		}
	}
}

func TestSSHTransportAgentAuth(t *testing.T) {
	srv := startTestSSHServer(t)
	host, port := splitHostPort(t, srv.addr)

	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: srv.clientKey}); err != nil {
		t.Fatalf("add key to agent: %v", err)
	}

	sockPath := filepath.Join(t.TempDir(), "agent.sock")
	lc := net.ListenConfig{}
	agentLn, err := lc.Listen(t.Context(), "unix", sockPath)
	if err != nil {
		t.Fatalf("listen agent unix socket: %v", err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := agentLn.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer func() { _ = c.Close() }()
				_ = agent.ServeAgent(ring, c)
			})
		}
	})
	t.Cleanup(func() {
		_ = agentLn.Close()
		wg.Wait()
	})

	t.Setenv("SSH_AUTH_SOCK", sockPath)

	tr, err := Open(t.Context(), map[string]any{
		"host":        host,
		"port":        port,
		"user":        "alice",
		"known_hosts": srv.knownHosts,
	})
	if err != nil {
		t.Fatalf("Open via SSH_AUTH_SOCK: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	res, err := tr.Run(t.Context(), core.Cmd{Name: "echo", Args: []string{"agent-ok"}})
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "agent-ok" {
		t.Fatalf("Run via agent = (%q, %v), want agent-ok", res.Stdout, err)
	}
}

func TestSSHTransportHostKeyRejection(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	srv := startTestSSHServer(t)
	host, port := splitHostPort(t, srv.addr)

	t.Run("unknown host rejected", func(t *testing.T) {
		emptyKH := filepath.Join(t.TempDir(), "known_hosts")
		if err := os.WriteFile(emptyKH, nil, 0o600); err != nil {
			t.Fatalf("write empty known_hosts: %v", err)
		}
		_, err := Dial(t.Context(), Config{
			Host:         host,
			Port:         port,
			User:         "alice",
			IdentityFile: srv.keyFile,
			KnownHosts:   emptyKH,
		})
		if err == nil {
			t.Fatal("expected unknown host to be rejected")
		}
		if !knownhosts.IsHostUnknown(err) {
			t.Fatalf("expected host unknown error, got: %v", err)
		}
	})

	t.Run("mismatched host key rejected", func(t *testing.T) {
		_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate other key: %v", err)
		}
		otherSigner, err := gossh.NewSignerFromKey(otherPriv)
		if err != nil {
			t.Fatalf("other signer: %v", err)
		}
		wrongKH := filepath.Join(t.TempDir(), "known_hosts")
		line := knownhosts.Line([]string{srv.addr}, otherSigner.PublicKey()) + "\n"
		if err := os.WriteFile(wrongKH, []byte(line), 0o600); err != nil {
			t.Fatalf("write wrong known_hosts: %v", err)
		}
		_, err = Dial(t.Context(), Config{
			Host:         host,
			Port:         port,
			User:         "alice",
			IdentityFile: srv.keyFile,
			KnownHosts:   wrongKH,
		})
		if err == nil {
			t.Fatal("expected mismatched host key to be rejected")
		}
		if !knownhosts.IsHostKeyChanged(err) {
			t.Fatalf("expected host key changed error, got: %v", err)
		}
	})
}
