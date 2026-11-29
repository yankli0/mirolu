package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
}

func TestParseStatMode(t *testing.T) {
	cases := []struct {
		name      string
		hex       string
		wantPerm  os.FileMode
		wantLink  bool
		wantDir   bool
		wantError bool
	}{
		{name: "regular 0644", hex: "81a4\n", wantPerm: 0o644},
		{name: "regular 0600", hex: "8180", wantPerm: 0o600},
		{name: "symlink", hex: "a1ff\n", wantPerm: 0o777, wantLink: true},
		{name: "dir 0755", hex: "41ed", wantPerm: 0o755, wantDir: true},
		{name: "invalid", hex: "not-hex", wantError: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fi, err := parseStatMode(tc.hex)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error for %q, got fi=%+v", tc.hex, fi)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseStatMode(%q): %v", tc.hex, err)
			}
			if !fi.Exists || fi.Mode.Perm() != tc.wantPerm || fi.IsSymlink != tc.wantLink || fi.Mode.IsDir() != tc.wantDir {
				t.Fatalf("parseStatMode(%q) = %+v", tc.hex, fi)
			}
		})
	}
}
