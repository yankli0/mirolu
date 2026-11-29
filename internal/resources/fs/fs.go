// Package fs provides built-in filesystem resources (fs.file, fs.symlink) on top of core.Transport.
package fs

import (
	"fmt"
	iofs "io/fs"
	"strconv"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "fs" resource namespace ("fs.file", "fs.symlink").
type Provider struct{}

func (Provider) Namespace() string  { return "fs" }
func (Provider) Subtypes() []string { return []string{"file", "symlink"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	switch subtype {
	case "file":
		return decodeFile(raw)
	case "symlink":
		return decodeSymlink(raw)
	default:
		return nil, fmt.Errorf("fs: unknown subtype %q", subtype)
	}
}

func decodeFile(raw map[string]any) (File, error) {
	var f File
	for k, v := range raw {
		switch k {
		case "path":
			s, ok := v.(string)
			if !ok {
				return File{}, fmt.Errorf("fs.file: path must be string")
			}
			f.Path = s
		case "content":
			s, ok := v.(string)
			if !ok {
				return File{}, fmt.Errorf("fs.file: content must be string")
			}
			f.Content = []byte(s)
		case "mode":
			mode, err := parseMode(v)
			if err != nil {
				return File{}, fmt.Errorf("fs.file: mode: %w", err)
			}
			f.Mode = mode
		case "sudo":
			b, ok := v.(bool)
			if !ok {
				return File{}, fmt.Errorf("fs.file: sudo must be bool")
			}
			f.Sudo = b
		case "sensitive":
			b, ok := v.(bool)
			if !ok {
				return File{}, fmt.Errorf("fs.file: sensitive must be bool")
			}
			f.Sensitive = b
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return File{}, fmt.Errorf("fs.file: requires: %w", err)
			}
			f.Deps = deps
		default:
			return File{}, fmt.Errorf("fs.file: unknown field %q", k)
		}
	}
	if f.Path == "" {
		return File{}, fmt.Errorf("fs.file: path is required")
	}
	return f, nil
}

func decodeSymlink(raw map[string]any) (Symlink, error) {
	var s Symlink
	for k, v := range raw {
		switch k {
		case "target":
			str, ok := v.(string)
			if !ok {
				return Symlink{}, fmt.Errorf("fs.symlink: target must be string")
			}
			s.Target = str
		case "link":
			str, ok := v.(string)
			if !ok {
				return Symlink{}, fmt.Errorf("fs.symlink: link must be string")
			}
			s.Link = str
		case "force":
			b, ok := v.(bool)
			if !ok {
				return Symlink{}, fmt.Errorf("fs.symlink: force must be bool")
			}
			s.Force = b
		case "sudo":
			b, ok := v.(bool)
			if !ok {
				return Symlink{}, fmt.Errorf("fs.symlink: sudo must be bool")
			}
			s.Sudo = b
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return Symlink{}, fmt.Errorf("fs.symlink: requires: %w", err)
			}
			s.Deps = deps
		default:
			return Symlink{}, fmt.Errorf("fs.symlink: unknown field %q", k)
		}
	}
	if s.Target == "" || s.Link == "" {
		return Symlink{}, fmt.Errorf("fs.symlink: target and link are required")
	}
	return s, nil
}

func parseMode(v any) (iofs.FileMode, error) {
	switch m := v.(type) {
	case string:
		u, err := strconv.ParseUint(m, 8, 32)
		if err != nil {
			return 0, err
		}
		return iofs.FileMode(u), nil
	case int:
		if m < 0 || m > 0o7777 {
			return 0, fmt.Errorf("mode %d out of range", m)
		}
		return iofs.FileMode(m), nil
	case int64:
		if m < 0 || m > 0o7777 {
			return 0, fmt.Errorf("mode %d out of range", m)
		}
		return iofs.FileMode(m), nil
	default:
		return 0, fmt.Errorf("unsupported mode type %T", v)
	}
}

func parseStringSlice(v any) ([]string, error) {
	switch s := v.(type) {
	case []string:
		return s, nil
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("expected string element, got %T", item)
			}
			out = append(out, str)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected string slice, got %T", v)
	}
}
