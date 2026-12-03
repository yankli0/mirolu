package core_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

type stubTransport struct {
	info core.FileInfo
	data []byte
}

func (s stubTransport) Run(context.Context, core.Cmd) (core.CmdResult, error) {
	return core.CmdResult{}, nil
}
func (s stubTransport) Stat(context.Context, string, bool) (core.FileInfo, error) {
	return s.info, nil
}
func (s stubTransport) ReadFile(context.Context, string, bool) ([]byte, error) {
	return s.data, nil
}
func (s stubTransport) WriteFile(context.Context, string, []byte, fs.FileMode, bool) error {
	return nil
}
func (s stubTransport) MkdirAll(context.Context, string, fs.FileMode, bool) error { return nil }
func (s stubTransport) Symlink(context.Context, string, string, bool) error       { return nil }
func (s stubTransport) Close() error                                              { return nil }

func TestFileModeUnmarshalJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		want    fs.FileMode
		wantErr bool
	}{
		{name: "octal string", input: `"0600"`, want: 0o600},
		{name: "octal string 644", input: `"0644"`, want: 0o644},
		{name: "empty string", input: `""`, want: 0},
		{name: "null", input: `null`, want: 0},
		{name: "integer", input: `420`, want: 0o644},
		{name: "invalid octal", input: `"0999"`, wantErr: true},
		{name: "out of range int", input: `99999`, wantErr: true},
		{name: "float", input: `0.5`, wantErr: true},
		{name: "bool", input: `true`, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got core.FileMode
			err := json.Unmarshal([]byte(tc.input), &got)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got %04o", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.input, err)
			}
			if got.Perm() != tc.want {
				t.Fatalf("got %04o, want %04o", got.Perm(), tc.want)
			}
		})
	}
}

func TestChangeMarshalJSONRedactsSensitive(t *testing.T) {
	t.Parallel()

	const canary = "CANARY_SECRET_VALUE_991"
	ch := core.Change{
		ResourceID: "fs.file:/etc/secret",
		Action:     core.ActionUpdate,
		Summary:    "update /etc/secret",
		Before:     "old-" + canary,
		After:      "new-" + canary,
		Sensitive:  true,
	}

	raw, err := json.Marshal(ch)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), canary) {
		t.Fatalf("sensitive change leaked canary in JSON: %s", raw)
	}
	if !strings.Contains(string(raw), `"(sensitive)"`) {
		t.Fatalf("expected (sensitive) summary in JSON, got %s", raw)
	}
}

func TestCheckFile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("sensitive create never populates After", func(t *testing.T) {
		t.Parallel()
		ch, err := core.CheckFile(ctx, stubTransport{}, "/etc/secret", []byte("CANARY_991"), 0o600, false, true)
		if err != nil {
			t.Fatalf("CheckFile: %v", err)
		}
		if ch.Action != core.ActionCreate || ch.After != "" || ch.Summary != "(sensitive)" {
			t.Fatalf("unexpected sensitive create change: %+v", ch)
		}
	})

	t.Run("mode only update reports chmod", func(t *testing.T) {
		t.Parallel()
		tr := stubTransport{
			info: core.FileInfo{Exists: true, Mode: 0o644},
			data: []byte("same"),
		}
		ch, err := core.CheckFile(ctx, tr, "/etc/foo", []byte("same"), 0o600, false, false)
		if err != nil {
			t.Fatalf("CheckFile: %v", err)
		}
		if ch.Action != core.ActionUpdate || !strings.Contains(ch.Summary, "chmod") {
			t.Fatalf("expected chmod summary, got %+v", ch)
		}
	})

	t.Run("sensitive update never populates Before or After", func(t *testing.T) {
		t.Parallel()
		tr := stubTransport{
			info: core.FileInfo{Exists: true, Mode: 0o600},
			data: []byte("OLD_CANARY"),
		}
		ch, err := core.CheckFile(ctx, tr, "/etc/secret", []byte("NEW_CANARY"), 0o600, false, true)
		if err != nil {
			t.Fatalf("CheckFile: %v", err)
		}
		if ch.Action != core.ActionUpdate || ch.Before != "" || ch.After != "" || ch.Summary != "(sensitive)" {
			t.Fatalf("unexpected sensitive update change: %+v", ch)
		}
	})
}

func TestCmdNotFound(t *testing.T) {
	t.Parallel()
	if !core.CmdNotFound(core.CmdResult{ExitCode: 127}, errors.New("exit 127")) {
		t.Fatal("expected exit 127 to be CmdNotFound")
	}
	if !core.CmdNotFound(core.CmdResult{ExitCode: -1}, errors.New("exec: executable file not found in $PATH")) {
		t.Fatal("expected executable file not found to be CmdNotFound")
	}
	if core.CmdNotFound(core.CmdResult{ExitCode: 1}, errors.New("exit 1")) {
		t.Fatal("exit 1 should not be CmdNotFound")
	}
}
