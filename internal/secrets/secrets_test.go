package secrets_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"filippo.io/age/armor"

	"github.com/yankli0/mirolu/internal/secrets"
)

func encryptAge(t *testing.T, recipient age.Recipient, plaintext []byte, armored bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	var dst bytes.Buffer

	if armored {
		aw := armor.NewWriter(&dst)
		w, err := age.Encrypt(aw, recipient)
		if err != nil {
			t.Fatalf("age.Encrypt (armored): %v", err)
		}
		if _, err := w.Write(plaintext); err != nil {
			t.Fatalf("write plaintext: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("close encrypt writer: %v", err)
		}
		if err := aw.Close(); err != nil {
			t.Fatalf("close armor writer: %v", err)
		}
		return dst.Bytes()
	}

	w, err := age.Encrypt(&buf, recipient)
	if err != nil {
		t.Fatalf("age.Encrypt: %v", err)
	}
	if _, err := w.Write(plaintext); err != nil {
		t.Fatalf("write plaintext: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close encrypt writer: %v", err)
	}
	return buf.Bytes()
}

func writeFile0600(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestIdentityResolutionPrecedence(t *testing.T) {
	home := t.TempDir()
	envPath := filepath.Join(home, "env-age.txt")
	flagPath := filepath.Join(home, "flag-age.txt")

	// 1. Default ~/.config/mirolu/age.txt
	sDefault := secrets.NewStore("",
		secrets.WithEnv(func(string) string { return "" }),
		secrets.WithHomeDir(func() (string, error) { return home, nil }),
	)
	got, err := sDefault.ResolveIdentityPath()
	if err != nil {
		t.Fatalf("ResolveIdentityPath(default): %v", err)
	}
	wantDefault := filepath.Join(home, ".config", "mirolu", "age.txt")
	if got != wantDefault {
		t.Fatalf("default path = %q, want %q", got, wantDefault)
	}

	// 2. $MIROLU_AGE_IDENTITY overrides default
	sEnv := secrets.NewStore("",
		secrets.WithEnv(func(k string) string {
			if k == secrets.EnvIdentity {
				return envPath
			}
			return ""
		}),
		secrets.WithHomeDir(func() (string, error) { return home, nil }),
	)
	got, err = sEnv.ResolveIdentityPath()
	if err != nil {
		t.Fatalf("ResolveIdentityPath(env): %v", err)
	}
	if got != envPath {
		t.Fatalf("env path = %q, want %q", got, envPath)
	}

	// 3. Explicit --identity flag overrides $MIROLU_AGE_IDENTITY
	sFlag := secrets.NewStore(flagPath,
		secrets.WithEnv(func(k string) string {
			if k == secrets.EnvIdentity {
				return envPath
			}
			return ""
		}),
		secrets.WithHomeDir(func() (string, error) { return home, nil }),
	)
	got, err = sFlag.ResolveIdentityPath()
	if err != nil {
		t.Fatalf("ResolveIdentityPath(flag): %v", err)
	}
	if got != flagPath {
		t.Fatalf("flag path = %q, want %q", got, flagPath)
	}

	// 4. Tilde expansion
	sTilde := secrets.NewStore("~/keys/my-age.txt",
		secrets.WithHomeDir(func() (string, error) { return home, nil }),
	)
	got, err = sTilde.ResolveIdentityPath()
	if err != nil {
		t.Fatalf("ResolveIdentityPath(tilde): %v", err)
	}
	if want := filepath.Join(home, "keys", "my-age.txt"); got != want {
		t.Fatalf("tilde path = %q, want %q", got, want)
	}
}

func TestAgeRoundTripBinaryAndArmored(t *testing.T) {
	dir := t.TempDir()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity: %v", err)
	}

	idPath := filepath.Join(dir, "age.txt")
	writeFile0600(t, idPath, []byte("# comment line\n"+id.String()+"\n"))

	store := secrets.NewStore(idPath)
	const want = "db_password = \"CANARY_AGE_ROUNDTRIP_42\"\n"

	for _, tc := range []struct {
		name    string
		armored bool
	}{
		{name: "binary", armored: false},
		{name: "armored", armored: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ct := encryptAge(t, id.Recipient(), []byte(want), tc.armored)
			encPath := filepath.Join(dir, tc.name+".toml.age")
			writeFile0600(t, encPath, ct)

			got, err := store.DecryptFile(encPath)
			if err != nil {
				t.Fatalf("DecryptFile(%s): %v", tc.name, err)
			}
			if string(got) != want {
				t.Fatalf("decrypted = %q, want %q", string(got), want)
			}
		})
	}
}

func TestAgeSSHExplicitIdentity(t *testing.T) {
	dir := t.TempDir()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}

	sshID, err := agessh.NewRSAIdentity(rsaKey)
	if err != nil {
		t.Fatalf("agessh.NewRSAIdentity: %v", err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(rsaKey),
	})
	keyPath := filepath.Join(dir, "explicit_ssh_key")
	writeFile0600(t, keyPath, pemBytes)

	const want = "ssh-backed-secret-payload"
	ct := encryptAge(t, sshID.Recipient(), []byte(want), false)
	encPath := filepath.Join(dir, "secret.age")
	writeFile0600(t, encPath, ct)

	store := secrets.NewStore(keyPath)
	got, err := store.DecryptFile(encPath)
	if err != nil {
		t.Fatalf("DecryptFile(agessh): %v", err)
	}
	if string(got) != want {
		t.Fatalf("decrypted = %q, want %q", string(got), want)
	}
}

func TestLazyIdentityLoadingAndErrors(t *testing.T) {
	missingID := filepath.Join(t.TempDir(), "does-not-exist.txt")

	// Constructing Store must not touch disk or fail when no decryption is requested.
	store := secrets.NewStore(missingID)

	// Requesting decryption fails fast with missing identity error.
	if _, err := store.Decrypt([]byte("not-even-used")); err == nil {
		t.Fatal("expected error when identity file is missing")
	} else if !strings.Contains(err.Error(), missingID) {
		t.Fatalf("error %q should reference missing identity path %q", err.Error(), missingID)
	}

	// Wrong identity error
	dir := t.TempDir()
	id1, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity(1): %v", err)
	}
	id2, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity(2): %v", err)
	}
	id2Path := filepath.Join(dir, "wrong.txt")
	writeFile0600(t, id2Path, []byte(id2.String()+"\n"))

	const canary = "CANARY_WRONG_KEY_999"
	ct := encryptAge(t, id1.Recipient(), []byte(canary), false)
	encPath := filepath.Join(dir, "secret.age")
	writeFile0600(t, encPath, ct)

	wrongStore := secrets.NewStore(id2Path)
	_, err = wrongStore.DecryptFile(encPath)
	if err == nil {
		t.Fatal("expected error decrypting with wrong identity")
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatalf("error leaked plaintext canary: %v", err)
	}

	// Empty identity file error
	emptyIDPath := filepath.Join(dir, "empty.txt")
	writeFile0600(t, emptyIDPath, []byte("# only comments\n"))
	emptyStore := secrets.NewStore(emptyIDPath)
	if _, err := emptyStore.Decrypt(ct); err == nil {
		t.Fatal("expected error for empty identity file")
	}
}

func TestZeroDiskWritesOfPlaintext(t *testing.T) {
	workDir := t.TempDir()
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("GenerateHybridIdentity: %v", err)
	}
	idPath := filepath.Join(workDir, "age.txt")
	writeFile0600(t, idPath, []byte(id.String()+"\n"))

	const canary = "CANARY_NO_DISK_WRITE_777"
	encPath := filepath.Join(workDir, "payload.age")
	writeFile0600(t, encPath, encryptAge(t, id.Recipient(), []byte(canary), false))

	beforeWork, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatalf("ReadDir(workDir): %v", err)
	}

	store := secrets.NewStore(idPath)
	plain, err := store.DecryptFile(encPath)
	if err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}
	if string(plain) != canary {
		t.Fatalf("plaintext = %q, want %q", string(plain), canary)
	}

	afterWork, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatalf("ReadDir(workDir): %v", err)
	}
	if len(afterWork) != len(beforeWork) {
		t.Fatalf("workDir file count changed: before=%d after=%d", len(beforeWork), len(afterWork))
	}

	afterTmp, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("ReadDir(tmpDir): %v", err)
	}
	if len(afterTmp) != 0 {
		t.Fatalf("expected zero temp files in TMPDIR, found %d", len(afterTmp))
	}
}
