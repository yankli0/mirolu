package engine

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// MachineState is persisted on each Node at ~/.local/state/mirolu/state.json (mode 0600, no sudo).
type MachineState struct {
	Node      string                        `json:"node"`
	RunID     string                        `json:"run_id"`
	UpdatedAt time.Time                     `json:"updated_at"`
	Resources map[string]core.ResourceState `json:"resources"`
}

func statePath(facts core.Facts) (string, error) {
	if home := facts.String("home"); home != "" {
		return filepath.Join(home, ".local", "state", "mirolu", "state.json"), nil
	}
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "mirolu", "state.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve state path: %w", err)
	}
	return filepath.Join(home, ".local", "state", "mirolu", "state.json"), nil
}

func loadState(ctx context.Context, tr core.Transport, path string) (MachineState, bool, error) {
	info, err := tr.Stat(ctx, path, false)
	if err != nil {
		return MachineState{}, false, err
	}
	if !info.Exists {
		return MachineState{Resources: map[string]core.ResourceState{}}, false, nil
	}

	data, err := tr.ReadFile(ctx, path, false)
	if errors.Is(err, fs.ErrNotExist) {
		return MachineState{Resources: map[string]core.ResourceState{}}, false, nil
	}
	if err != nil {
		return MachineState{}, false, err
	}
	var st MachineState
	if err := json.Unmarshal(data, &st); err != nil {
		return MachineState{}, false, err
	}
	if st.Resources == nil {
		st.Resources = map[string]core.ResourceState{}
	}
	return st, true, nil
}

func saveState(ctx context.Context, tr core.Transport, path string, st MachineState) error {
	if st.Resources == nil {
		st.Resources = map[string]core.ResourceState{}
	}
	raw, err := json.Marshal(st, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return tr.WriteFile(ctx, path, append(raw, '\n'), 0o600, false)
}
