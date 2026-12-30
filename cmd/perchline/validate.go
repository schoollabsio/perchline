package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/schoollabsio/perchline/perchline"
)

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfgPath := resolveConfigPath(cf)
	if cfgPath == "" {
		return fmt.Errorf("validate: --config is required")
	}
	cfg, err := perchline.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	problems := validateConfig(cfg, *cf.dataDir)
	if len(problems) == 0 {
		fmt.Printf("OK: %d operator(s) in %s\n", len(cfg.Operators), cfgPath)
		return nil
	}
	fmt.Fprintf(os.Stderr, "INVALID: %d problem(s) in %s\n", len(problems), cfgPath)
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "  - %s\n", p)
	}
	return fmt.Errorf("validation failed")
}

// validateConfig returns human-readable problems in the config. Phase 3
// swaps the basic cron check for robfig/cron parsing.
func validateConfig(cfg *perchline.Config, dataDir string) []string {
	var problems []string
	seen := map[string]bool{}
	// shared provider registry entries.
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := cfg.Providers[name]
		for _, p2 := range perchline.ProviderEntryProblems(name, p, "") {
			problems = append(problems, p2)
		}
	}
	for i := range cfg.Operators {
		d := cfg.Operators[i]
		prefix := "operator"
		if d.ID != "" {
			prefix = "operator " + d.ID
		}
		if d.ID == "" {
			problems = append(problems, prefix+": missing id")
		}
		if seen[d.ID] {
			problems = append(problems, prefix+": duplicate id")
		}
		seen[d.ID] = true
		// The definition rule has one owner: the CLI and the API enforce the
		// same rule, because the answer comes from the same function call. The
		// CLI keeps only its entry-point checks (id, uniqueness, import
		// resolution, file existence) here.
		def := &perchline.Operator{
			ID:          d.ID,
			Name:        d.Name,
			Prompt:      d.Prompt,
			Permissions: d.Permissions,
			MaxRuntime:  d.MaxRuntime,
		}
		for _, p := range perchline.OperatorDefProblems(def) {
			problems = append(problems, prefix+": "+p)
		}
		// imports must resolve to existing library files.
		for _, key := range d.Imports {
			raw, ok := cfg.Libraries[key]
			if !ok {
				problems = append(problems, prefix+": imports key "+key+" not in libraries")
				continue
			}
			path := resolveLibPath(raw)
			if _, err := os.Stat(path); err != nil {
				problems = append(problems, prefix+": library "+key+" not found: "+raw)
			}
		}
		// schedule.
		if d.Schedule != nil {
			if err := perchline.ValidateSchedule(d.Schedule); err != nil {
				problems = append(problems, prefix+": "+err.Error())
			}
		}
		// custom providers. The model is resolved the same way Resolve and
		// the launch path resolve it: the operator's model, else the config default.
		model := d.Model
		if model == "" {
			model = cfg.Defaults.Model
		}
		for _, p := range perchline.ProviderProblems(cfg.Providers, d.Provider, model) {
			problems = append(problems, prefix+": "+p)
		}
	}
	return problems
}

// resolveLibPath turns a library reference (file://~/... or a bare path)
// into an absolute filesystem path for existence checks.
func resolveLibPath(raw string) string {
	p := raw
	if strings.HasPrefix(p, "file://") {
		p = p[len("file://"):]
	}
	if strings.HasPrefix(p, "~") || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	return p
}
