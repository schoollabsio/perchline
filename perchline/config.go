package perchline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the top-level YAML document (the init source for operators and
// organizational Lines). The store is authoritative after initialization.
type Config struct {
	Strict    bool                      `yaml:"strict,omitempty" json:"strict"`
	Defaults  OperatorDefaults          `yaml:"defaults,omitempty" json:"defaults"`
	Libraries map[string]string         `yaml:"libraries,omitempty" json:"libraries"`
	Providers map[string]CustomProvider `yaml:"providers,omitempty" json:"providers,omitempty"`
	Lines     []Line                    `yaml:"lines,omitempty" json:"lines,omitempty"`
	Operators []OperatorDef             `yaml:"agents" json:"agents"`
}

// OperatorDefaults are applied to any operator that omits a field.
type OperatorDefaults struct {
	Model      string `yaml:"model,omitempty" json:"model,omitempty"`
	MaxRuntime string `yaml:"max_runtime,omitempty" json:"max_runtime,omitempty"`
	MaxRounds  int    `yaml:"max_rounds,omitempty" json:"max_rounds,omitempty"`
}

// OperatorDef is an operator as written in YAML.
type OperatorDef struct {
	ID              string    `yaml:"id" json:"id"`
	Name            string    `yaml:"name" json:"name"`
	Description     string    `yaml:"description,omitempty" json:"description,omitempty"`
	Prompt          string    `yaml:"prompt" json:"prompt"`
	Model           string    `yaml:"model,omitempty" json:"model,omitempty"`
	Provider        string    `yaml:"provider,omitempty" json:"provider,omitempty"`
	ModelOpts       ModelOpts `yaml:"model_opts,omitempty" json:"model_opts,omitempty"`
	Permissions     Perms     `yaml:"permissions" json:"permissions"`
	Imports         []string  `yaml:"imports,omitempty" json:"imports,omitempty"`
	Schedule        *Schedule `yaml:"schedule,omitempty" json:"schedule"`
	WebhookSecret   string    `yaml:"webhook_secret,omitempty" json:"webhook_secret,omitempty"`
	MaxRuntime      string    `yaml:"max_runtime,omitempty" json:"max_runtime,omitempty"`
	MaxRounds       int       `yaml:"max_rounds,omitempty" json:"max_rounds,omitempty"`
	Enabled         *bool     `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	DelegateTargets []string  `yaml:"delegate_targets,omitempty" json:"delegate_targets,omitempty"`
	LineID          string    `yaml:"line_id,omitempty" json:"line_id,omitempty"`
}

// LoadConfig reads and parses a YAML config file.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	// Inline providers are gone: they now live in the top-level providers:
	// section. Reject the old shape explicitly rather than silently dropping
	// it (a custom provider would otherwise vanish).
	var probe struct {
		Operators []struct {
			ID        string
			Providers map[string]CustomProvider `yaml:"providers"`
		} `yaml:"agents"`
	}
	if err := yaml.Unmarshal(b, &probe); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	var legacy []string
	for _, a := range probe.Operators {
		if len(a.Providers) > 0 {
			legacy = append(legacy, a.ID)
		}
	}
	if len(legacy) > 0 {
		return nil, fmt.Errorf("operator(s) %s carry inline providers — move them to the top-level providers: section (operators now reference providers by name)", strings.Join(legacy, ", "))
	}
	return &c, nil
}

// Operator returns the operator def with the given id, or ErrOperatorNotFound.
func (c *Config) Operator(id string) (*OperatorDef, error) {
	for i := range c.Operators {
		if c.Operators[i].ID == id {
			return &c.Operators[i], nil
		}
	}
	return nil, ErrOperatorNotFound
}

// Resolve turns a YAML def into a fully-populated runtime Operator, applying
// defaults and resolving import keys to absolute file:// paths.
func (d OperatorDef) Resolve(defaults OperatorDefaults, libraries map[string]string, dataDir string) *Operator {
	a := &Operator{
		ID:              d.ID,
		Name:            d.Name,
		Description:     d.Description,
		Prompt:          d.Prompt,
		Model:           firstNonEmpty(d.Model, defaults.Model),
		DelegateTargets: d.DelegateTargets,
		LineID:          strings.TrimSpace(d.LineID),
		Provider:        d.Provider,
		ModelOpts:       d.ModelOpts,
		Permissions:     d.Permissions,
		Schedule:        d.Schedule,
		WebhookSecret:   d.WebhookSecret,
		MaxRounds:       firstNonZero(d.MaxRounds, defaults.MaxRounds),
		Enabled:         true,
		Source:          SourceYAML,
	}
	if d.MaxRuntime != "" {
		a.MaxRuntime = d.MaxRuntime
	} else if defaults.MaxRuntime != "" {
		a.MaxRuntime = defaults.MaxRuntime
	} else {
		a.MaxRuntime = "3m"
	}
	if d.Enabled != nil {
		a.Enabled = *d.Enabled
	}
	a.Imports = resolveImports(d.Imports, libraries, dataDir)
	return a
}

// resolveImports maps import keys to absolute file:// library paths,
// expanding a leading ~ to the user's home directory.
func resolveImports(keys []string, libraries map[string]string, dataDir string) map[string]string {
	if len(keys) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		raw, ok := libraries[key]
		if !ok {
			continue
		}
		out[key] = expandPath(raw)
	}
	return out
}

// expandPath expands a leading ~ in a path. Values are typically
// file://~/... ; the file:// prefix is preserved and ~ after it is expanded.
func expandPath(p string) string {
	prefix := ""
	rest := p
	if strings.HasPrefix(rest, "file://") {
		prefix = "file://"
		rest = rest[len("file://"):]
	}
	rest = expandHome(rest)
	return prefix + rest
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~") || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func firstNonEmpty(first string, rest ...string) string {
	if first != "" {
		return first
	}
	for _, s := range rest {
		if s != "" {
			return s
		}
	}
	return ""
}

func firstNonZero(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}
