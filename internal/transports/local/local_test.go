package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

func TestLocalTransportWriteStatSymlink(t *testing.T) {
	tr := New()
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "dir", "config.txt")

	info, err := tr.Stat(t.Context(), path, false)
	if err != nil || info.Exists {
		t.Fatalf("expected non-existent path, got info=%+v err=%v", info, err)
	}

	want := []byte("hello world\n")
	if err := tr.WriteFile(t.Context(), path, want, 0o600, false); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	info, err = tr.Stat(t.Context(), path, false)
	if err != nil || !info.Exists || info.IsSymlink || info.Mode.Perm() != 0o600 {
		t.Fatalf("unexpected Stat: info=%+v err=%v", info, err)
	}

	got, err := tr.ReadFile(t.Context(), path, false)
	if err != nil || string(got) != string(want) {
		t.Fatalf("ReadFile = %q, err=%v; want %q", got, err, want)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".mirolu-") {
			t.Fatalf("found leftover temp file %q", e.Name())
		}
	}

	link := filepath.Join(dir, "links", "current")
	if err := tr.Symlink(t.Context(), path, link, false); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	linkInfo, err := tr.Stat(t.Context(), link, false)
	if err != nil || !linkInfo.Exists || !linkInfo.IsSymlink || linkInfo.LinkTarget != path {
		t.Fatalf("unexpected symlink Stat: info=%+v err=%v", linkInfo, err)
	}

	subDir := filepath.Join(dir, "a", "b", "c")
	if err := tr.MkdirAll(t.Context(), subDir, 0o700, false); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	dirInfo, err := tr.Stat(t.Context(), subDir, false)
	if err != nil || !dirInfo.Exists || !dirInfo.Mode.IsDir() || dirInfo.Mode.Perm() != 0o700 {
		t.Fatalf("unexpected dir Stat: info=%+v err=%v", dirInfo, err)
	}

	res, err := tr.Run(t.Context(), core.Cmd{
		Name: "sh",
		Args: []string{"-c", `printf "%s" "$MIROLU_TEST_ENV"`},
		Env:  map[string]string{"MIROLU_TEST_ENV": "ok-env"},
	})
	if err != nil || string(res.Stdout) != "ok-env" {
		t.Fatalf("Run with Env = (%q, %v), want ok-env", res.Stdout, err)
	}
}
