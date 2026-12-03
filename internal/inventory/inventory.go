// Package inventory loads declarative Node and Module configurations from disk.
package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/pkg/core"
)

// SecretDecryptor decrypts an encrypted file on disk into plaintext bytes.
// Optional hook wired in Stage 7; nil for secret-free inventories.
type SecretDecryptor interface {
	DecryptFile(path string) ([]byte, error)
}

// Option customizes a Loader.
type Option func(*Loader)

// WithSecretDecryptor configures an optional decryptor for encrypted files.
func WithSecretDecryptor(d SecretDecryptor) Option {
	return func(l *Loader) { l.decryptor = d }
}

// WithHostname overrides os.Hostname for deterministic Node selection in tests.
func WithHostname(fn func() (string, error)) Option {
	return func(l *Loader) { l.hostnameFn = fn }
}

// WithIgnoreHostname disables the local-hostname verification guard.
func WithIgnoreHostname(ignore bool) Option {
	return func(l *Loader) { l.ignoreHostname = ignore }
}

// ResolveConfigDir resolves the inventory root from --config, $MIROLU_CONFIG, or ".".
func ResolveConfigDir(flagDir string) string {
	if dir := strings.TrimSpace(flagDir); dir != "" {
		return dir
	}
	if dir := strings.TrimSpace(os.Getenv("MIROLU_CONFIG")); dir != "" {
		return dir
	}
	return "."
}

// Loader loads declarative Nodes and Modules from a config directory via Registry.
type Loader struct {
	configDir      string
	reg            *registry.Registry
	decryptor      SecretDecryptor
	hostnameFn     func() (string, error)
	ignoreHostname bool
}

// NewLoader constructs a Loader for configDir using reg.
func NewLoader(configDir string, reg *registry.Registry, opts ...Option) *Loader {
	if reg == nil {
		reg = registry.New()
	}
	l := &Loader{
		configDir:  configDir,
		reg:        reg,
		hostnameFn: os.Hostname,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(l)
		}
	}
	return l
}

type nodeSpec struct {
	Name      string           `json:"name"`
	Transport map[string]any   `json:"transport"`
	Facts     core.Facts       `json:"facts"`
	Modules   []moduleRefSpec  `json:"modules"`
	Resources []map[string]any `json:"resources"`
}

type moduleRefSpec struct {
	Name   string         `json:"name"`
	Inputs map[string]any `json:"inputs"`
}

type moduleSpec struct {
	Resources []map[string]any `json:"resources"`
}

type moduleTemplateData struct {
	Name   string
	Facts  core.Facts
	Inputs map[string]any
}

// ListNodes returns the sorted names of all nodes declared under nodes/.
func (l *Loader) ListNodes() ([]string, error) {
	nodesDir := filepath.Join(l.configDir, "nodes")
	entries, err := os.ReadDir(nodesDir)
	if err != nil {
		return nil, fmt.Errorf("list nodes in %s: %w", nodesDir, err)
	}

	supported := make(map[string]struct{})
	for _, ext := range l.reg.SupportedExtensions() {
		supported[ext] = struct{}{}
	}

	seen := make(map[string]string)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if _, ok := supported[ext]; !ok {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if prev, dup := seen[name]; dup {
			return nil, fmt.Errorf("duplicate node %q: found both %s and %s", name, prev, entry.Name())
		}
		seen[name] = entry.Name()
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// LoadNode loads a single Node by name (defaulting to os.Hostname when name is empty).
func (l *Loader) LoadNode(ctx context.Context, name string) (core.Node, error) {
	targetName := strings.TrimSpace(name)
	if targetName == "" {
		host, err := l.hostnameFn()
		if err != nil {
			return core.Node{}, fmt.Errorf("determine local hostname: %w", err)
		}
		targetName = strings.TrimSpace(host)
		if targetName == "" {
			return core.Node{}, errors.New("local hostname is empty; specify --node")
		}
	}

	nodePath, ext, err := l.findFile("nodes", targetName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.Node{}, l.nodeNotFoundError(targetName)
		}
		return core.Node{}, err
	}

	rawBytes, err := os.ReadFile(nodePath)
	if err != nil {
		return core.Node{}, fmt.Errorf("read node %s: %w", nodePath, err)
	}
	rawMap, err := l.reg.Parse(ext, rawBytes)
	if err != nil {
		return core.Node{}, fmt.Errorf("parse node %s: %w", nodePath, err)
	}

	var spec nodeSpec
	if err := core.DecodeMap(rawMap, &spec); err != nil {
		return core.Node{}, fmt.Errorf("decode node %s: %w", nodePath, err)
	}

	nodeName := targetName
	if spec.Name != "" && spec.Name != targetName {
		return core.Node{}, fmt.Errorf("node %s declares mismatched name %q", nodePath, spec.Name)
	}
	if spec.Facts == nil {
		spec.Facts = core.Facts{}
	}

	transportType, transportCfg, err := extractTransport(spec.Transport)
	if err != nil {
		return core.Node{}, fmt.Errorf("node %q transport: %w", nodeName, err)
	}

	if transportType == "local" && !l.ignoreHostname {
		host, err := l.hostnameFn()
		if err != nil {
			return core.Node{}, fmt.Errorf("verify local hostname for node %q: %w", nodeName, err)
		}
		if host != nodeName {
			return core.Node{}, fmt.Errorf("local hostname %q does not match target node %q (pass --ignore-hostname to override)", host, nodeName)
		}
	}

	modules := make([]core.Module, 0, len(spec.Modules)+1)
	for _, ref := range spec.Modules {
		mod, err := l.loadModule(nodeName, spec.Facts, ref)
		if err != nil {
			return core.Node{}, err
		}
		modules = append(modules, mod)
	}
	if len(spec.Resources) > 0 {
		res, err := l.decodeResources(spec.Resources, filepath.Dir(nodePath))
		if err != nil {
			return core.Node{}, fmt.Errorf("node %q inline resources: %w", nodeName, err)
		}
		modules = append(modules, core.Module{
			Name:      "inline",
			Resources: res,
		})
	}

	tr, err := l.reg.OpenTransport(ctx, transportType, transportCfg)
	if err != nil {
		return core.Node{}, fmt.Errorf("open transport %q for node %q: %w", transportType, nodeName, err)
	}

	return core.Node{
		Name:      nodeName,
		Facts:     spec.Facts,
		Transport: tr,
		Modules:   modules,
	}, nil
}

func (l *Loader) findFile(subdir, name string) (string, string, error) {
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", "", fmt.Errorf("invalid %s name %q", subdir, name)
	}
	var matches []string
	var matchedExt string
	for _, ext := range l.reg.SupportedExtensions() {
		candidate := filepath.Join(l.configDir, subdir, name+ext)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			matches = append(matches, candidate)
			matchedExt = ext
		}
	}
	if len(matches) == 0 {
		return "", "", fmt.Errorf("%s %q: %w", subdir, name, os.ErrNotExist)
	}
	if len(matches) > 1 {
		return "", "", fmt.Errorf("duplicate %s %q: %s", subdir, name, strings.Join(matches, ", "))
	}
	return matches[0], matchedExt, nil
}

func (l *Loader) nodeNotFoundError(name string) error {
	nodes, err := l.ListNodes()
	if err != nil || len(nodes) == 0 {
		return fmt.Errorf("node %q not found in %s", name, filepath.Join(l.configDir, "nodes"))
	}
	return fmt.Errorf("node %q not found (available nodes: %s)", name, strings.Join(nodes, ", "))
}

func extractTransport(raw map[string]any) (string, map[string]any, error) {
	if len(raw) == 0 {
		return "local", nil, nil
	}
	cfg := maps.Clone(raw)
	rawType, ok := cfg["type"]
	delete(cfg, "type")
	if !ok {
		return "local", cfg, nil
	}
	transportType, ok := rawType.(string)
	if !ok || strings.TrimSpace(transportType) == "" {
		return "", nil, errors.New("transport.type must be a non-empty string")
	}
	return transportType, cfg, nil
}

func (l *Loader) loadModule(nodeName string, facts core.Facts, ref moduleRefSpec) (core.Module, error) {
	modName := strings.TrimSpace(ref.Name)
	if modName == "" {
		return core.Module{}, fmt.Errorf("node %q: module entry missing required \"name\"", nodeName)
	}
	modPath, ext, err := l.findFile("modules", modName)
	if err != nil {
		return core.Module{}, fmt.Errorf("node %q module %q: %w", nodeName, modName, err)
	}

	rawBytes, err := os.ReadFile(modPath)
	if err != nil {
		return core.Module{}, fmt.Errorf("read module %s: %w", modPath, err)
	}

	inputs := ref.Inputs
	if inputs == nil {
		inputs = map[string]any{}
	}
	tmpl, err := template.New(filepath.Base(modPath)).Option("missingkey=error").Parse(string(rawBytes))
	if err != nil {
		return core.Module{}, fmt.Errorf("parse template for module %q (%s): %w", modName, modPath, err)
	}
	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, moduleTemplateData{
		Name:   nodeName,
		Facts:  facts,
		Inputs: inputs,
	}); err != nil {
		return core.Module{}, fmt.Errorf("render template for module %q (%s): %w", modName, modPath, err)
	}

	rawMap, err := l.reg.Parse(ext, rendered.Bytes())
	if err != nil {
		return core.Module{}, fmt.Errorf("parse rendered module %q (%s): %w", modName, modPath, err)
	}
	var spec moduleSpec
	if err := core.DecodeMap(rawMap, &spec); err != nil {
		return core.Module{}, fmt.Errorf("decode module %q (%s): %w", modName, modPath, err)
	}

	res, err := l.decodeResources(spec.Resources, filepath.Dir(modPath))
	if err != nil {
		return core.Module{}, fmt.Errorf("module %q: %w", modName, err)
	}
	return core.Module{
		Name:      modName,
		Resources: res,
	}, nil
}

func (l *Loader) decodeResources(rawList []map[string]any, baseDir string) ([]core.Resource, error) {
	out := make([]core.Resource, 0, len(rawList))
	for i, raw := range rawList {
		fields := maps.Clone(raw)
		rawType, ok := fields["type"]
		if !ok {
			return nil, fmt.Errorf("resource[%d]: missing required \"type\" field", i)
		}
		resType, ok := rawType.(string)
		if !ok || strings.TrimSpace(resType) == "" {
			return nil, fmt.Errorf("resource[%d]: \"type\" must be a non-empty string", i)
		}
		delete(fields, "type")

		if err := resolveSource(fields, baseDir); err != nil {
			return nil, fmt.Errorf("resource[%d] (%s): %w", i, resType, err)
		}

		res, err := l.reg.DecodeResource(resType, fields)
		if err != nil {
			return nil, fmt.Errorf("resource[%d] (%s): %w", i, resType, err)
		}
		if v, ok := res.(core.Validatable); ok {
			if err := v.Validate(); err != nil {
				return nil, fmt.Errorf("resource[%d] (%s): %w", i, resType, err)
			}
		}
		out = append(out, res)
	}
	return out, nil
}

func resolveSource(fields map[string]any, baseDir string) error {
	rawSource, ok := fields["source"]
	if !ok {
		return nil
	}
	if _, hasContent := fields["content"]; hasContent {
		return errors.New("cannot specify both \"source\" and \"content\"")
	}
	src, ok := rawSource.(string)
	if !ok || strings.TrimSpace(src) == "" {
		return errors.New("\"source\" must be a non-empty string")
	}
	if !filepath.IsAbs(src) {
		src = filepath.Join(baseDir, src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read source %q: %w", src, err)
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("source %q is not valid UTF-8 (binary files are not supported)", src)
	}
	delete(fields, "source")
	fields["content"] = string(data)
	return nil
}
