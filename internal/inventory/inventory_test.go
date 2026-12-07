package inventory_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/inventory"
	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestResolveConfigDir(t *testing.T) {
	t.Setenv("MIROLU_CONFIG", "/env/config")

	if got := inventory.ResolveConfigDir("/flag/config"); got != "/flag/config" {
		t.Fatalf("flag precedence: got %q, want /flag/config", got)
	}
	if got := inventory.ResolveConfigDir(""); got != "/env/config" {
		t.Fatalf("env precedence: got %q, want /env/config", got)
	}

	t.Setenv("MIROLU_CONFIG", "")
	if got := inventory.ResolveConfigDir(""); got != "." {
		t.Fatalf("default fallback: got %q, want .", got)
	}
}

func TestLoaderListAndLoadTOMLAndJSON(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "nodes", "alpha.toml"), `
name = "alpha"

[transport]
type = "local"

[facts]
role = "workstation"

[[resources]]
type = "fs.file"
path = "/tmp/alpha.txt"
content = "hello alpha"
mode = "0640"
`)
	writeFile(t, filepath.Join(dir, "nodes", "beta.json"), `{
  "name": "beta",
  "facts": {"role": "server"},
  "resources": [
    {"type": "fs.dir", "path": "/tmp/beta", "mode": "0750"}
  ]
}`)
	writeFile(t, filepath.Join(dir, "nodes", "README.md"), "# ignored\n")

	loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))

	nodes, err := loader.ListNodes()
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if !slices.Equal(nodes, []string{"alpha", "beta"}) {
		t.Fatalf("ListNodes = %v, want [alpha beta]", nodes)
	}

	alpha, err := loader.LoadNode(t.Context(), "alpha")
	if err != nil {
		t.Fatalf("LoadNode(alpha): %v", err)
	}
	if alpha.Name != "alpha" || alpha.Facts.String("role") != "workstation" || alpha.Transport == nil {
		t.Fatalf("unexpected alpha node: %+v", alpha)
	}
	if len(alpha.Modules) != 1 || len(alpha.Modules[0].Resources) != 1 {
		t.Fatalf("unexpected alpha modules: %+v", alpha.Modules)
	}
	if alpha.Modules[0].Resources[0].ID() != "fs.file:/tmp/alpha.txt" {
		t.Fatalf("resource ID = %q", alpha.Modules[0].Resources[0].ID())
	}

	beta, err := loader.LoadNode(t.Context(), "beta")
	if err != nil {
		t.Fatalf("LoadNode(beta): %v", err)
	}
	if beta.Name != "beta" || beta.Facts.String("role") != "server" || len(beta.Modules) != 1 {
		t.Fatalf("unexpected beta node: %+v", beta)
	}
}

func TestLoaderRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "nodes", "bad.toml"), `
name = "bad"
unknown_top_level = true
`)
	loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
	if _, err := loader.LoadNode(t.Context(), "bad"); err == nil {
		t.Fatal("expected error for unknown top-level field in node file")
	}
}

func TestLoaderModulesAndTemplates(t *testing.T) {
	t.Parallel()

	t.Run("renders conditionals and loops over Name, Facts, Inputs", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "workstation.toml"), `
name = "workstation"

[facts]
role = "desktop"
user = "demo"

[[modules]]
name = "base"

  [modules.inputs]
  packages = ["git", "zsh"]
  enable_extra = true
`)
		writeFile(t, filepath.Join(dir, "modules", "base.toml"), `
[[resources]]
type = "fs.file"
path = "/etc/motd"
content = "node={{ .Name }} role={{ .Facts.role }} user={{ .Facts.user }}"

{{ range .Inputs.packages }}
[[resources]]
type = "fs.dir"
path = "/opt/{{ . }}"
{{ end }}

{{ if .Inputs.enable_extra }}
[[resources]]
type = "fs.file"
path = "/etc/extra"
content = "extra"
{{ end }}
`)

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		node, err := loader.LoadNode(t.Context(), "workstation")
		if err != nil {
			t.Fatalf("LoadNode: %v", err)
		}
		if len(node.Modules) != 1 || node.Modules[0].Name != "base" {
			t.Fatalf("modules = %+v, want [base]", node.Modules)
		}
		got := make([]string, 0, len(node.Modules[0].Resources))
		for _, r := range node.Modules[0].Resources {
			got = append(got, r.ID())
		}
		want := []string{"fs.file:/etc/motd", "fs.dir:/opt/git", "fs.dir:/opt/zsh", "fs.file:/etc/extra"}
		if !slices.Equal(got, want) {
			t.Fatalf("resource IDs = %v, want %v", got, want)
		}
	})

	t.Run("fails fast on missing template key", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
[[modules]]
name = "broken"
`)
		writeFile(t, filepath.Join(dir, "modules", "broken.toml"), `
[[resources]]
type = "fs.file"
path = "/etc/motd"
content = "{{ .Facts.does_not_exist }}"
`)
		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		if _, err := loader.LoadNode(t.Context(), "demo"); err == nil {
			t.Fatal("expected error for missing template key")
		}
	})

	t.Run("fails fast on template syntax error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
[[modules]]
name = "syntax"
`)
		writeFile(t, filepath.Join(dir, "modules", "syntax.toml"), `{{ if .Name }}`)
		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		if _, err := loader.LoadNode(t.Context(), "demo"); err == nil {
			t.Fatal("expected template syntax error")
		}
	})
}

func TestLoaderSourceResolution(t *testing.T) {
	t.Parallel()

	t.Run("loads relative UTF-8 source into content", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
[[modules]]
name = "shell"
`)
		writeFile(t, filepath.Join(dir, "modules", "shell.toml"), `
[[resources]]
type = "fs.file"
path = "/home/demo/.zshrc"
source = "files/zshrc"
mode = "0644"
`)
		writeFile(t, filepath.Join(dir, "modules", "files", "zshrc"), "# demo zshrc\nexport EDITOR=vim\n")

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		node, err := loader.LoadNode(t.Context(), "demo")
		if err != nil {
			t.Fatalf("LoadNode: %v", err)
		}
		tr := fake.New()
		if _, err := node.Modules[0].Resources[0].Apply(t.Context(), core.ResourceContext{Transport: tr}); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		got, err := tr.ReadFile(t.Context(), "/home/demo/.zshrc", false)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != "# demo zshrc\nexport EDITOR=vim\n" {
			t.Fatalf("content = %q, want zshrc body", string(got))
		}
	})

	t.Run("rejects non-UTF-8 binary source file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
[[resources]]
type = "fs.file"
path = "/tmp/bin"
source = "blob.bin"
`)
		if err := os.WriteFile(filepath.Join(dir, "nodes", "blob.bin"), []byte{0xff, 0xfe, 0x00, 0x80}, 0o600); err != nil {
			t.Fatalf("write binary: %v", err)
		}

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		_, err := loader.LoadNode(t.Context(), "demo")
		if err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("expected UTF-8 error, got %v", err)
		}
	})

	t.Run("rejects both source and content", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
[[resources]]
type = "fs.file"
path = "/tmp/both"
source = "a.txt"
content = "inline"
`)
		writeFile(t, filepath.Join(dir, "nodes", "a.txt"), "from file")

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		if _, err := loader.LoadNode(t.Context(), "demo"); err == nil {
			t.Fatal("expected error when both source and content are set")
		}
	})
}

func TestLoaderNodeSelectionAndHostnameGuard(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "nodes", "alpha.toml"), `name = "alpha"`)
	writeFile(t, filepath.Join(dir, "nodes", "beta.toml"), `name = "beta"`)

	t.Run("defaults to local hostname when name omitted", func(t *testing.T) {
		t.Parallel()
		loader := inventory.NewLoader(dir, registry.New(), inventory.WithHostname(func() (string, error) {
			return "beta", nil
		}))
		node, err := loader.LoadNode(t.Context(), "")
		if err != nil {
			t.Fatalf("LoadNode(''): %v", err)
		}
		if node.Name != "beta" {
			t.Fatalf("node.Name = %q, want beta", node.Name)
		}
	})

	t.Run("lists known nodes on miss instead of falling back", func(t *testing.T) {
		t.Parallel()
		loader := inventory.NewLoader(dir, registry.New(), inventory.WithHostname(func() (string, error) {
			return "unknown-host", nil
		}))
		_, err := loader.LoadNode(t.Context(), "")
		if err == nil {
			t.Fatal("expected error on missing node")
		}
		if !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "beta") {
			t.Fatalf("expected available nodes in error, got: %v", err)
		}
	})

	t.Run("rejects local node when hostname mismatches unless ignoreHostname is set", func(t *testing.T) {
		t.Parallel()
		loader := inventory.NewLoader(dir, registry.New(), inventory.WithHostname(func() (string, error) {
			return "other-host", nil
		}))
		_, err := loader.LoadNode(t.Context(), "alpha")
		if err == nil || !strings.Contains(err.Error(), "--ignore-hostname") {
			t.Fatalf("expected hostname mismatch error mentioning --ignore-hostname, got: %v", err)
		}

		override := inventory.NewLoader(dir, registry.New(),
			inventory.WithHostname(func() (string, error) { return "other-host", nil }),
			inventory.WithIgnoreHostname(true),
		)
		node, err := override.LoadNode(t.Context(), "alpha")
		if err != nil || node.Name != "alpha" {
			t.Fatalf("LoadNode with ignoreHostname: (%+v, %v)", node, err)
		}
	})

	t.Run("validates decoded resources via core.Validatable", func(t *testing.T) {
		t.Parallel()
		badDir := t.TempDir()
		writeFile(t, filepath.Join(badDir, "nodes", "demo.toml"), `
name = "demo"
[[resources]]
type = "fs.file"
content = "missing path"
`)
		loader := inventory.NewLoader(badDir, registry.New(), inventory.WithIgnoreHostname(true))
		if _, err := loader.LoadNode(t.Context(), "demo"); err == nil {
			t.Fatal("expected validation error for fs.file missing path")
		}
	})
}

type stubDecryptor struct {
	files map[string][]byte
	calls []string
	err   error
}

func (s *stubDecryptor) DecryptFile(path string) ([]byte, error) {
	s.calls = append(s.calls, path)
	if s.err != nil {
		return nil, s.err
	}
	if data, ok := s.files[path]; ok {
		return data, nil
	}
	return nil, fmt.Errorf("encrypted fixture %s: %w", path, os.ErrNotExist)
}

func TestLoaderSecretsAndAutoTainting(t *testing.T) {
	t.Parallel()

	const canary = "CANARY_MIROLU_991"

	t.Run("secret-free node never invokes decryptor", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "plain.toml"), `
name = "plain"
[[resources]]
type = "fs.file"
path = "/tmp/plain.txt"
content = "hello"
`)
		dec := &stubDecryptor{err: errors.New("decryptor must not be called")}
		loader := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(dec),
		)
		node, err := loader.LoadNode(t.Context(), "plain")
		if err != nil {
			t.Fatalf("LoadNode(plain): %v", err)
		}
		if len(dec.calls) != 0 {
			t.Fatalf("expected 0 decrypt calls for secret-free node, got %v", dec.calls)
		}
		sr, ok := node.Modules[0].Resources[0].(core.SensitiveResource)
		if !ok || sr.IsSensitive() {
			t.Fatalf("plain resource should not be sensitive")
		}
	})

	t.Run("age whole-file source and secret:// refs auto-taint supported resources", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
secrets = ["secrets/shared.toml.age", "secrets/demo.toml.age"]

[[modules]]
name = "app"
`)
		writeFile(t, filepath.Join(dir, "modules", "app.toml"), `
[[resources]]
type = "fs.file"
path = "/etc/app/whole.key"
source = "secrets/whole.key.age"

[[resources]]
type = "fs.file"
path = "/etc/app/db.conf"
content = "secret://db.password"

[[resources]]
type = "cmd.run"
name = "migrate"
check = "true"
run = "echo ok"
[resources.env]
DB_PASS = "secret://db.password"
API_KEY = "secret://api.token"

[[resources]]
type = "quadlet.unit"
name = "app.container"
content = "secret://quadlet.unit_body"

[[resources]]
type = "systemd.unit"
name = "secret://svc.name"
user = true

[[resources]]
type = "fs.file"
path = "/etc/app/public.conf"
content = "public=1"
`)
		wholeAgePath := filepath.Join(dir, "secrets", "whole.key.age")
		sharedPath := filepath.Join(dir, "secrets", "shared.toml.age")
		demoPath := filepath.Join(dir, "secrets", "demo.toml.age")
		writeFile(t, wholeAgePath, "ciphertext")
		writeFile(t, sharedPath, "ciphertext")
		writeFile(t, demoPath, "ciphertext")

		dec := &stubDecryptor{
			files: map[string][]byte{
				wholeAgePath: []byte("WHOLE=" + canary + "\n"),
				sharedPath: []byte(`
[db]
password = "old-shared-password"
[api]
token = "API_` + canary + `"
[quadlet]
unit_body = "[Container]\nImage=alpine\nEnvironment=SECRET=` + canary + `\n"
[svc]
name = "app-secret.service"
`),
				demoPath: []byte(`
[db]
password = "DB_` + canary + `"
`),
			},
		}

		loader := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(dec),
		)
		node, err := loader.LoadNode(t.Context(), "demo")
		if err != nil {
			t.Fatalf("LoadNode(demo): %v", err)
		}
		res := node.Modules[0].Resources
		if len(res) != 6 {
			t.Fatalf("got %d resources, want 6", len(res))
		}

		// First 5 resources consumed secrets and must be auto-tainted.
		for i := range 5 {
			sr, ok := res[i].(core.SensitiveResource)
			if !ok || !sr.IsSensitive() {
				t.Fatalf("resource[%d] (%s) expected Sensitive=true", i, res[i].ID())
			}
		}
		// Optional interfaces (Triggerable on cmd.run and systemd.unit) must remain intact (no wrapper structs).
		if _, ok := res[2].(core.Triggerable); !ok {
			t.Fatal("cmd.run lost core.Triggerable interface")
		}
		if _, ok := res[4].(core.Triggerable); !ok {
			t.Fatal("systemd.unit lost core.Triggerable interface")
		}
		// 6th resource did not consume secrets and must remain non-sensitive.
		if sr, ok := res[5].(core.SensitiveResource); ok && sr.IsSensitive() {
			t.Fatal("non-secret resource in same module must not be tainted")
		}

		// Verify decrypted contents and merged override (demo overrides shared) delivered via Transport.
		tr := fake.New()
		if _, err := res[0].Apply(t.Context(), core.ResourceContext{Transport: tr}); err != nil {
			t.Fatalf("Apply whole.key: %v", err)
		}
		if f := tr.Files["/etc/app/whole.key"]; f == nil || string(f.Data) != "WHOLE="+canary+"\n" || f.Mode.Perm() != 0o600 {
			t.Fatalf("whole.key = %+v", f)
		}
		if _, err := res[1].Apply(t.Context(), core.ResourceContext{Transport: tr}); err != nil {
			t.Fatalf("Apply db.conf: %v", err)
		}
		if f := tr.Files["/etc/app/db.conf"]; f == nil || string(f.Data) != "DB_"+canary || f.Mode.Perm() != 0o600 {
			t.Fatalf("db.conf = %+v", f)
		}
	})

	t.Run("rejects unsupported resource type and redacts decode error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
secrets = ["secrets/shared.toml.age"]
[[resources]]
type = "fs.dir"
path = "secret://dir.path"
`)
		sharedPath := filepath.Join(dir, "secrets", "shared.toml.age")
		writeFile(t, sharedPath, "ciphertext")
		dec := &stubDecryptor{
			files: map[string][]byte{
				sharedPath: []byte("[dir]\npath = \"/srv/" + canary + "\"\n"),
			},
		}
		loader := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(dec),
		)
		_, err := loader.LoadNode(t.Context(), "demo")
		if err == nil {
			t.Fatal("expected error for secret:// on unsupported fs.dir resource")
		}
		if strings.Contains(err.Error(), canary) {
			t.Fatalf("error leaked canary: %v", err)
		}
		if !strings.Contains(err.Error(), "[redacted sensitive error]") {
			t.Fatalf("expected redacted sensitive error, got: %v", err)
		}
	})

	t.Run("rejects world-accessible mode on secret-tainted fs.file without leaking canary", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"
secrets = ["secrets/shared.toml.age"]
[[resources]]
type = "fs.file"
path = "/etc/secret.conf"
content = "secret://app.token"
mode = "0644"
`)
		sharedPath := filepath.Join(dir, "secrets", "shared.toml.age")
		writeFile(t, sharedPath, "ciphertext")
		dec := &stubDecryptor{
			files: map[string][]byte{
				sharedPath: []byte("[app]\ntoken = \"" + canary + "\"\n"),
			},
		}
		loader := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(dec),
		)
		_, err := loader.LoadNode(t.Context(), "demo")
		if err == nil {
			t.Fatal("expected validation failure for world-accessible sensitive fs.file")
		}
		if strings.Contains(err.Error(), canary) {
			t.Fatalf("error leaked canary: %v", err)
		}
	})

	t.Run("rejects non-UTF-8 decrypted .age source and invalid secret TOML without leaking canary", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nodes", "bin.toml"), `
name = "bin"
[[resources]]
type = "fs.file"
path = "/etc/bin.key"
source = "secrets/bin.age"
`)
		binAge := filepath.Join(dir, "secrets", "bin.age")
		writeFile(t, binAge, "ciphertext")
		dec := &stubDecryptor{
			files: map[string][]byte{
				binAge: {0xff, 0xfe, 0x00, 0x80},
			},
		}
		loader := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(dec),
		)
		if _, err := loader.LoadNode(t.Context(), "bin"); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Fatalf("expected UTF-8 error for binary .age source, got: %v", err)
		}

		// Invalid TOML syntax in decrypted secret file must not leak plaintext lines.
		writeFile(t, filepath.Join(dir, "nodes", "badtoml.toml"), `
name = "badtoml"
secrets = ["secrets/broken.toml.age"]
[[resources]]
type = "fs.file"
path = "/etc/secret"
content = "secret://a.b"
`)
		brokenPath := filepath.Join(dir, "secrets", "broken.toml.age")
		writeFile(t, brokenPath, "ciphertext")
		decBad := &stubDecryptor{
			files: map[string][]byte{
				brokenPath: []byte("broken = " + canary + " [invalid\n"),
			},
		}
		loaderBad := inventory.NewLoader(dir, registry.New(),
			inventory.WithIgnoreHostname(true),
			inventory.WithSecretDecryptor(decBad),
		)
		_, err := loaderBad.LoadNode(t.Context(), "badtoml")
		if err == nil {
			t.Fatal("expected parse error for invalid decrypted TOML")
		}
		if strings.Contains(err.Error(), canary) {
			t.Fatalf("parse error leaked canary: %v", err)
		}
	})
}

func TestLoadNodeGlobalFacts(t *testing.T) {
	t.Parallel()

	t.Run("merges root facts.toml beneath node facts and exposes to modules", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "facts.toml"), `
user = "alice"
role = "default"

[git]
name = "Alice"
email = "alice@example.com"
branch = "main"
`)
		writeFile(t, filepath.Join(dir, "nodes", "workstation.toml"), `
name = "workstation"

[facts]
role = "workstation"

[facts.git]
email = "work@example.com"

[[modules]]
name = "profile"
`)
		writeFile(t, filepath.Join(dir, "modules", "profile.toml"), `
[[resources]]
type = "fs.file"
path = "/home/{{ .Facts.user }}/info.txt"
content = "{{ .Facts.role }}:{{ .Facts.git.name }}:{{ .Facts.git.email }}:{{ .Facts.git.branch }}"
`)

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		node, err := loader.LoadNode(t.Context(), "workstation")
		if err != nil {
			t.Fatalf("LoadNode() error = %v", err)
		}
		if got := node.Facts.String("user"); got != "alice" {
			t.Fatalf("Facts.user = %q, want alice", got)
		}
		if got := node.Facts.String("role"); got != "workstation" {
			t.Fatalf("Facts.role = %q, want workstation", got)
		}
		if len(node.Modules) != 1 || len(node.Modules[0].Resources) != 1 {
			t.Fatalf("unexpected modules/resources: %+v", node.Modules)
		}
		res := node.Modules[0].Resources[0]
		if got := res.ID(); got != "fs.file:/home/alice/info.txt" {
			t.Fatalf("resource ID = %q, want fs.file:/home/alice/info.txt", got)
		}
		ch, err := res.Check(t.Context(), core.ResourceContext{Transport: fake.New(), Facts: node.Facts})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		want := "workstation:Alice:work@example.com:main"
		if ch.After != want {
			t.Fatalf("file content = %q, want %q", ch.After, want)
		}
	})

	t.Run("rejects duplicate root facts files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "facts.toml"), `user = "alice"`)
		writeFile(t, filepath.Join(dir, "facts.json"), `{"user": "bob"}`)
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `name = "demo"`)

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		_, err := loader.LoadNode(t.Context(), "demo")
		if err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate facts error, got: %v", err)
		}
	})
}

func TestLoadNodeNestedModulesAndRootFiles(t *testing.T) {
	t.Parallel()

	t.Run("loads nested modules and resolves root files/ source", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "files", "motd.txt"), "hello nested\n")
		writeFile(t, filepath.Join(dir, "modules", "base", "system.toml"), `
[[resources]]
type = "fs.file"
path = "/etc/motd"
source = "files/motd.txt"
`)
		writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), `
name = "demo"

[[modules]]
name = "base/system"
`)

		loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
		node, err := loader.LoadNode(t.Context(), "demo")
		if err != nil {
			t.Fatalf("LoadNode() error = %v", err)
		}
		if len(node.Modules) != 1 || node.Modules[0].Name != "base/system" {
			t.Fatalf("unexpected modules: %+v", node.Modules)
		}
		ch, err := node.Modules[0].Resources[0].Check(t.Context(), core.ResourceContext{Transport: fake.New()})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if ch.After != "hello nested\n" {
			t.Fatalf("content = %q, want %q", ch.After, "hello nested\n")
		}
	})

	t.Run("rejects path traversal in nested module names", func(t *testing.T) {
		t.Parallel()
		for _, bad := range []string{"../escape", "base/../escape", "/abs/mod", "base/", `base\sub`} {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "nodes", "demo.toml"), fmt.Sprintf("name = \"demo\"\n[[modules]]\nname = %q\n", bad))
			loader := inventory.NewLoader(dir, registry.New(), inventory.WithIgnoreHostname(true))
			if _, err := loader.LoadNode(t.Context(), "demo"); err == nil {
				t.Fatalf("expected error for invalid module name %q", bad)
			}
		}
	})
}
