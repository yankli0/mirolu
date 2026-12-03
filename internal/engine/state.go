package engine

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// MachineState is persisted per node (~/.local/state/mirolu/<node>.json).
type MachineState struct {
	Node      string                        `json:"node"`
	RunID     string                        `json:"run_id"`
	UpdatedAt time.Time                     `json:"updated_at"`
	Resources map[string]core.ResourceState `json:"resources"`
}

// DefaultStateDir returns ~/.local/state/mirolu (or $XDG_STATE_HOME/mirolu).
func DefaultStateDir() (string, error) {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "mirolu"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "mirolu"), nil
}

// StatePath returns the state JSON path for nodeName inside dir.
func StatePath(dir, nodeName string) (string, error) {
	if nodeName == "" || strings.ContainsAny(nodeName, `/\`) || strings.Contains(nodeName, "..") {
		return "", fmt.Errorf("invalid node name %q", nodeName)
	}
	return filepath.Join(dir, nodeName+".json"), nil
}

// LoadState reads a node's MachineState JSON file (exists=false when missing).
func LoadState(path string) (MachineState, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return MachineState{}, false, nil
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

// SaveState atomically persists st to path with mode 0600.
func SaveState(path string, st MachineState) error {
	if st.Resources == nil {
		st.Resources = map[string]core.ResourceState{}
	}
	raw, err := json.Marshal(st, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
