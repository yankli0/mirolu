package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

func TestPreAuthSudo(t *testing.T) {
	cases := []struct {
		name      string
		needsSudo bool
		tty       bool
		euid      int
		runErr    error
		wantCalls int
		wantErr   bool
	}{
		{name: "no sudo resources", needsSudo: false, tty: true, euid: 1000, wantCalls: 0},
		{name: "non-tty stdin", needsSudo: true, tty: false, euid: 1000, wantCalls: 0},
		{name: "already root", needsSudo: true, tty: true, euid: 0, wantCalls: 0},
		{name: "tty non-root with sudo", needsSudo: true, tty: true, euid: 1000, wantCalls: 1},
		{name: "sudo validate failure", needsSudo: true, tty: true, euid: 1000, runErr: errors.New("denied"), wantCalls: 1, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := preAuthSudo(
				t.Context(),
				&bytes.Buffer{},
				&bytes.Buffer{},
				&bytes.Buffer{},
				tc.needsSudo,
				tc.tty,
				tc.euid,
				func(context.Context, io.Reader, io.Writer, io.Writer) error {
					calls++
					return tc.runErr
				},
			)
			if calls != tc.wantCalls {
				t.Fatalf("sudo -v calls = %d, want %d", calls, tc.wantCalls)
			}
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}
