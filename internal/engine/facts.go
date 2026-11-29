package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// ProbeFacts queries minimal host facts (hostname, user, home) via Transport.
func ProbeFacts(ctx context.Context, tr core.Transport) (core.Facts, error) {
	if tr == nil {
		return core.Facts{}, errors.New("nil transport")
	}

	hostRes, err := tr.Run(ctx, core.Cmd{Name: "uname", Args: []string{"-n"}})
	if err != nil {
		return core.Facts{}, fmt.Errorf("probe hostname: %w", err)
	}
	hostname := strings.TrimSpace(string(hostRes.Stdout))
	if hostname == "" {
		return core.Facts{}, errors.New("probe hostname: empty output")
	}

	userRes, err := tr.Run(ctx, core.Cmd{Name: "id", Args: []string{"-un"}})
	if err != nil {
		return core.Facts{}, fmt.Errorf("probe user: %w", err)
	}
	user := strings.TrimSpace(string(userRes.Stdout))
	if user == "" {
		return core.Facts{}, errors.New("probe user: empty output")
	}

	passwdRes, err := tr.Run(ctx, core.Cmd{Name: "getent", Args: []string{"passwd", user}})
	if err != nil {
		return core.Facts{}, fmt.Errorf("probe home for %q: %w", user, err)
	}
	home, err := parsePasswdHome(string(passwdRes.Stdout))
	if err != nil {
		return core.Facts{}, fmt.Errorf("probe home for %q: %w", user, err)
	}

	return core.Facts{
		Hostname: hostname,
		User:     user,
		Home:     home,
	}, nil
}

func parsePasswdHome(out string) (string, error) {
	line := strings.TrimSpace(out)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	fields := strings.Split(line, ":")
	if len(fields) < 6 || fields[5] == "" {
		return "", fmt.Errorf("malformed passwd entry %q", line)
	}
	return fields[5], nil
}
