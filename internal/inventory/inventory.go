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
	Secrets   []string         `json:"secrets"`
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
	nodeName := strings.TrimSpace(name)
	var localHost string
	if nodeName == "" {
		host, err := l.hostnameFn()
		if err != nil {
			return core.Node{}, fmt.Errorf("determine local hostname: %w", err)
		}
		localHost = strings.TrimSpace(host)
		if localHost == "" {
			return core.Node{}, errors.New("local hostname is empty; specify --node")
		}
		nodeName = localHost
	}

	nodePath, ext, err := l.findFile("nodes", nodeName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.Node{}, l.nodeNotFoundError(nodeName)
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

	if spec.Name != "" && spec.Name != nodeName {
		return core.Node{}, fmt.Errorf("node %s declares mismatched name %q", nodePath, spec.Name)
	}
	globalFacts, err := l.loadGlobalFacts()
	if err != nil {
		return core.Node{}, err
	}
	mergedFacts := make(core.Facts, len(globalFacts)+len(spec.Facts))
	mergeMaps(mergedFacts, globalFacts)
	mergeMaps(mergedFacts, spec.Facts)
	spec.Facts = mergedFacts

	transportType, transportCfg, err := extractTransport(spec.Transport)
	if err != nil {
		return core.Node{}, fmt.Errorf("node %q transport: %w", nodeName, err)
	}

	if transportType == "local" && !l.ignoreHostname {
		if localHost == "" {
			host, err := l.hostnameFn()
			if err != nil {
				return core.Node{}, fmt.Errorf("verify local hostname for node %q: %w", nodeName, err)
			}
			localHost = strings.TrimSpace(host)
		}
		if localHost != nodeName {
			return core.Node{}, fmt.Errorf("local hostname %q does not match node %q (pass --ignore-hostname to override)", localHost, nodeName)
		}
	}

	ns := &nodeSecrets{
		configDir: l.configDir,
		files:     spec.Secrets,
		reg:       l.reg,
		decryptor: l.decryptor,
	}

	modules := make([]core.Module, 0, len(spec.Modules)+1)
	for _, ref := range spec.Modules {
		mod, err := l.loadModule(nodeName, spec.Facts, ref, ns)
		if err != nil {
			return core.Node{}, err
		}
		modules = append(modules, mod)
	}
	if len(spec.Resources) > 0 {
		res, err := l.decodeResources(spec.Resources, filepath.Dir(nodePath), ns)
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

func (l *Loader) loadGlobalFacts() (core.Facts, error) {
	path, ext, err := l.findFile("", "facts")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read global facts %s: %w", path, err)
	}
	parsed, err := l.reg.Parse(ext, rawBytes)
	if err != nil {
		return nil, fmt.Errorf("parse global facts %s: %w", path, err)
	}
	return core.Facts(parsed), nil
}

func (l *Loader) findFile(subdir, name string) (string, string, error) {
	label := subdir
	if label == "" {
		label = "root"
	}
	allowNested := subdir == "modules"
	if !isValidRelName(name, allowNested) {
		return "", "", fmt.Errorf("invalid %s name %q", label, name)
	}
	var matches []string
	var matchedExt string
	for _, ext := range l.reg.SupportedExtensions() {
		candidate := filepath.Join(l.configDir, subdir, filepath.FromSlash(name)+ext)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			matches = append(matches, candidate)
			matchedExt = ext
		}
	}
	if len(matches) == 0 {
		return "", "", fmt.Errorf("%s %q: %w", label, name, os.ErrNotExist)
	}
	if len(matches) > 1 {
		return "", "", fmt.Errorf("duplicate %s %q: %s", label, name, strings.Join(matches, ", "))
	}
	return matches[0], matchedExt, nil
}

func isValidRelName(name string, allowNested bool) bool {
	if name == "" || strings.ContainsRune(name, '\\') {
		return false
	}
	if !allowNested {
		return !strings.ContainsRune(name, '/') && name != "." && name != ".."
	}
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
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

func (l *Loader) loadModule(nodeName string, facts core.Facts, ref moduleRefSpec, ns *nodeSecrets) (core.Module, error) {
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

	res, err := l.decodeResources(spec.Resources, filepath.Dir(modPath), ns)
	if err != nil {
		return core.Module{}, fmt.Errorf("module %q: %w", modName, err)
	}
	return core.Module{
		Name:      modName,
		Resources: res,
	}, nil
}

const secretRefPrefix = "secret://"

func (l *Loader) decodeResources(rawList []map[string]any, baseDir string, ns *nodeSecrets) ([]core.Resource, error) {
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

		label := safeResourceLabel(i, resType, raw)

		sourceTainted, err := l.resolveSource(fields, baseDir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		refTainted, err := resolveSecretRefs(fields, ns)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		tainted := sourceTainted || refTainted
		if tainted {
			fields["sensitive"] = true
		}

		res, err := l.reg.DecodeResource(resType, fields)
		if err != nil {
			if tainted {
				return nil, fmt.Errorf("%s: [redacted sensitive error]", label)
			}
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		out = append(out, res)
	}
	return out, nil
}

func safeResourceLabel(index int, resType string, preRaw map[string]any) string {
	for _, key := range []string{"path", "name"} {
		if v, ok := preRaw[key].(string); ok && v != "" && !strings.HasPrefix(v, secretRefPrefix) {
			return fmt.Sprintf("resource[%d] (%s:%s)", index, resType, v)
		}
	}
	return fmt.Sprintf("resource[%d] (%s)", index, resType)
}

func (l *Loader) resolveSource(fields map[string]any, baseDir string) (bool, error) {
	rawSource, ok := fields["source"]
	if !ok {
		return false, nil
	}
	if _, hasContent := fields["content"]; hasContent {
		return false, errors.New("cannot specify both \"source\" and \"content\"")
	}
	src, ok := rawSource.(string)
	if !ok || strings.TrimSpace(src) == "" {
		return false, errors.New("\"source\" must be a non-empty string")
	}

	resolved := src
	if !filepath.IsAbs(resolved) {
		candidate := filepath.Join(baseDir, resolved)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			rootCandidate := filepath.Join(l.configDir, resolved)
			if _, rootErr := os.Stat(rootCandidate); rootErr == nil {
				candidate = rootCandidate
			}
		}
		resolved = candidate
	}

	var data []byte
	var err error
	tainted := strings.HasSuffix(strings.ToLower(src), ".age")
	if tainted {
		if l.decryptor == nil {
			return false, fmt.Errorf("source %q requires a secret decryptor", src)
		}
		data, err = l.decryptor.DecryptFile(resolved)
		if err != nil {
			return false, fmt.Errorf("decrypt source %q: %w", src, err)
		}
	} else {
		data, err = os.ReadFile(resolved)
		if err != nil {
			return false, fmt.Errorf("read source %q: %w", resolved, err)
		}
	}

	if !utf8.Valid(data) {
		return false, fmt.Errorf("source %q is not valid UTF-8 (binary files are not supported)", src)
	}
	delete(fields, "source")
	fields["content"] = string(data)
	return tainted, nil
}

type nodeSecrets struct {
	configDir string
	files     []string
	reg       *registry.Registry
	decryptor SecretDecryptor

	loaded bool
	data   map[string]any
	err    error
}

func (ns *nodeSecrets) load() error {
	if ns.loaded {
		return ns.err
	}
	ns.loaded = true
	if len(ns.files) == 0 {
		ns.err = errors.New("no secret files declared on node (set secrets = [...])")
		return ns.err
	}
	if ns.decryptor == nil {
		ns.err = errors.New("no secret decryptor configured")
		return ns.err
	}

	merged := make(map[string]any)
	for _, rel := range ns.files {
		if !strings.HasSuffix(strings.ToLower(rel), ".age") {
			ns.err = fmt.Errorf("secret file %q must end with .age", rel)
			return ns.err
		}
		inner := rel[:len(rel)-len(".age")]
		ext := strings.ToLower(filepath.Ext(inner))
		if ext == "" {
			ns.err = fmt.Errorf("secret file %q must include a format extension before .age (e.g. .toml.age)", rel)
			return ns.err
		}

		fullPath := rel
		if !filepath.IsAbs(fullPath) {
			fullPath = filepath.Join(ns.configDir, rel)
		}
		plain, err := ns.decryptor.DecryptFile(fullPath)
		if err != nil {
			ns.err = fmt.Errorf("decrypt secret file %q: %w", rel, err)
			return ns.err
		}
		parsed, err := ns.reg.Parse(ext, plain)
		if err != nil {
			// Never include parser error details that might quote decrypted plaintext.
			ns.err = fmt.Errorf("parse decrypted secret file %q: invalid %s syntax", rel, ext)
			return ns.err
		}
		mergeMaps(merged, parsed)
	}
	ns.data = merged
	return nil
}

func (ns *nodeSecrets) lookup(dotPath string) (any, error) {
	if dotPath == "" {
		return nil, errors.New("empty secret:// reference")
	}
	parts := strings.Split(dotPath, ".")
	if slices.Contains(parts, "") {
		return nil, fmt.Errorf("invalid secret reference %q", secretRefPrefix+dotPath)
	}
	if err := ns.load(); err != nil {
		return nil, err
	}

	var cur any = ns.data
	for _, part := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("secret %q not found", dotPath)
		}
		val, exists := m[part]
		if !exists {
			return nil, fmt.Errorf("secret %q not found", dotPath)
		}
		cur = val
	}
	return cur, nil
}

func mergeMaps(dst, src map[string]any) {
	for k, v := range src {
		if srcSub, ok := v.(map[string]any); ok {
			if dstSub, ok := dst[k].(map[string]any); ok {
				mergeMaps(dstSub, srcSub)
				continue
			}
			copied := make(map[string]any, len(srcSub))
			mergeMaps(copied, srcSub)
			dst[k] = copied
			continue
		}
		dst[k] = v
	}
}

func resolveSecretRefs(fields map[string]any, ns *nodeSecrets) (bool, error) {
	tainted := false
	for k, v := range fields {
		resolved, hit, err := resolveSecretValue(v, ns)
		if err != nil {
			return false, err
		}
		if hit {
			fields[k] = resolved
			tainted = true
		}
	}
	return tainted, nil
}

func resolveSecretValue(v any, ns *nodeSecrets) (any, bool, error) {
	switch val := v.(type) {
	case string:
		if key, ok := strings.CutPrefix(val, secretRefPrefix); ok {
			resolved, err := ns.lookup(key)
			if err != nil {
				return nil, false, err
			}
			return resolved, true, nil
		}
		return val, false, nil
	case map[string]any:
		cloned := maps.Clone(val)
		tainted := false
		for k, elem := range cloned {
			resolved, hit, err := resolveSecretValue(elem, ns)
			if err != nil {
				return nil, false, err
			}
			if hit {
				cloned[k] = resolved
				tainted = true
			}
		}
		if !tainted {
			return val, false, nil
		}
		return cloned, true, nil
	case []any:
		cloned := slices.Clone(val)
		tainted := false
		for i, elem := range cloned {
			resolved, hit, err := resolveSecretValue(elem, ns)
			if err != nil {
				return nil, false, err
			}
			if hit {
				cloned[i] = resolved
				tainted = true
			}
		}
		if !tainted {
			return val, false, nil
		}
		return cloned, true, nil
	default:
		return v, false, nil
	}
}
