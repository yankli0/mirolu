package inventory_test

import (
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
