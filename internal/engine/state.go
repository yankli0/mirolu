package engine

import (
	"crypto/rand"
	"encoding/hex"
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

// DefaultStateDir returns the per-user state directory (~/.local/state/mirolu).
func DefaultStateDir() (string, error) {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "mirolu"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "mirolu"), nil
}

// StatePath returns the state file path for nodeName inside dir.
func StatePath(dir, nodeName string) (string, error) {
	if nodeName == "" || strings.ContainsAny(nodeName, `/\`) || strings.Contains(nodeName, "..") {
		return "", fmt.Errorf("invalid node name %q for state file", nodeName)
	}
	return filepath.Join(dir, nodeName+".json"), nil
}

// LoadNodeState loads MachineState for nodeName from DefaultStateDir.
func LoadNodeState(nodeName string) (core.MachineState, bool, error) {
	dir, err := DefaultStateDir()
	if err != nil {
		return core.MachineState{}, false, err
	}
	path, err := StatePath(dir, nodeName)
	if err != nil {
		return core.MachineState{}, false, err
	}
	return LoadState(path)
}

// LoadState reads and decodes a MachineState JSON file.
// When the file does not exist, it returns exists=false and err=nil.
func LoadState(path string) (core.MachineState, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.MachineState{}, false, nil
		}
		return core.MachineState{}, false, fmt.Errorf("read state %s: %w", path, err)
	}
	var st core.MachineState
	if err := json.Unmarshal(data, &st); err != nil {
		return core.MachineState{}, false, fmt.Errorf("decode state %s: %w", path, err)
	}
	if st.Resources == nil {
		st.Resources = make(map[string]core.ResourceState)
	}
	return st, true, nil
}

// SaveState atomically persists st to path with mode 0600.
func SaveState(path string, st core.MachineState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state dir %s: %w", dir, err)
	}
	if st.Resources == nil {
		st.Resources = make(map[string]core.ResourceState)
	}

	raw, err := json.Marshal(st, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod state file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close state file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename state file: %w", err)
	}
	cleanup = false
	return nil
}

func newRunID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d", time.Now().UTC().UnixNano())
}
