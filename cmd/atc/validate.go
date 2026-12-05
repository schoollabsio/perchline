package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/schoollabsio/atc/atc"
)

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfgPath := orATCConfig(cf)
	if cfgPath == "" {
		return fmt.Errorf("validate: --config is required")
	}
	cfg, err := atc.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	problems := validateConfig(cfg, *cf.dataDir)
	if len(problems) == 0 {
		fmt.Printf("OK: %d agent(s) in %s\n", len(cfg.Agents), cfgPath)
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
func validateConfig(cfg *atc.Config, dataDir string) []string {
	var problems []string
	seen := map[string]bool{}
	for i := range cfg.Agents {
		d := cfg.Agents[i]
		prefix := "agent"
		if d.ID != "" {
			prefix = "agent " + d.ID
		}
		if d.ID == "" {
			problems = append(problems, prefix+": missing id")
		}
		if seen[d.ID] {
			problems = append(problems, prefix+": duplicate id")
		}
		seen[d.ID] = true
		if d.Name == "" {
			problems = append(problems, prefix+": missing name")
		}
		if d.Prompt == "" {
			problems = append(problems, prefix+": missing prompt")
		}
		if len(d.Permissions.Net) == 0 && len(d.Permissions.Read) == 0 &&
			len(d.Permissions.Write) == 0 && len(d.Permissions.Env) == 0 {
			problems = append(problems, prefix+": no permissions declared (default-deny grants nothing)")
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
			if d.Schedule.Cron != "" && d.Schedule.Interval != "" {
				problems = append(problems, prefix+": schedule has both cron and interval")
			}
			if d.Schedule.Cron != "" {
				if _, err := cron.ParseStandard(d.Schedule.Cron); err != nil {
					problems = append(problems, prefix+": invalid cron "+d.Schedule.Cron+": "+err.Error())
				}
			}
			if d.Schedule.Interval != "" {
				if _, err := time.ParseDuration(d.Schedule.Interval); err != nil {
					problems = append(problems, prefix+": invalid interval "+d.Schedule.Interval)
				}
			}
		}
		// max_runtime.
		if rt := firstNonEmptyOrMaxRuntime(d); rt != "" {
			if _, err := time.ParseDuration(rt); err != nil {
				problems = append(problems, prefix+": invalid max_runtime "+rt)
			}
		}
	}
	return problems
}

func firstNonEmptyOrMaxRuntime(d atc.AgentDef) string {
	if d.MaxRuntime != "" {
		return d.MaxRuntime
	}
	return ""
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
