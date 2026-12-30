package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/schoollabsio/perchline/perchline"
)

// commonFlags are the flags shared by serve, run, list, and validate that
// locate the config, data dir, and the pi/deno binaries.
type commonFlags struct {
	config  *string
	dataDir *string
	piBin   *string
	denoBin *string
}

func (c *commonFlags) add(fs *flag.FlagSet) {
	c.config = fs.String("config", envOr("PERCHLINE_CONFIG", ""), "path to perchline.yaml")
	c.dataDir = fs.String("data-dir", envOr("PERCHLINE_DATA_DIR", defaultDataDir()), "Perchline data directory (~/.perchline)")
	c.piBin = fs.String("pi", envOr("PERCHLINE_PI_BINARY", "pi"), "pi binary path or name on PATH")
	c.denoBin = fs.String("deno", envOr("PERCHLINE_DENO_BINARY", "deno"), "deno binary path or name on PATH")
}

// execFlags configure the container execution backend (serve only).
type execFlags struct {
	execution *string
	image     *string
	memory    *string
	cpus      *string
	network   *string
	dockerBin *string
}

func (e *execFlags) add(fs *flag.FlagSet) {
	e.execution = fs.String("execution", envOr("PERCHLINE_EXECUTION", "in-process"), "execution mode: in-process | container")
	e.image = fs.String("image", envOr("PERCHLINE_IMAGE", ""), "base container image (execution=container)")
	e.memory = fs.String("memory", envOr("PERCHLINE_MEMORY", ""), "container memory limit (--memory)")
	e.cpus = fs.String("cpus", envOr("PERCHLINE_CPUS", ""), "container CPU limit (--cpus)")
	e.network = fs.String("network", envOr("PERCHLINE_NETWORK", "bridge"), "container network mode (--network); 'bridge' = default egress (needed for pi->provider), 'none' = no network")
	e.dockerBin = fs.String("docker-binary", envOr("PERCHLINE_DOCKER_BINARY", "docker"), "docker binary path or name on PATH")
}

// parseArgs peels leading positional arguments off args so that flags
// appearing after positionals are still parsed. flag.Parse stops at the
// first non-flag argument, so `perchline run <id> --config x` would otherwise
// ignore --config. It returns the positionals in order.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var positionals []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positionals = append(positionals, rest[0])
		args = rest[1:]
	}
	return positionals, nil
}

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".perchline"
	}
	return filepath.Join(home, ".perchline")
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

// resolveConfigPath resolves the config file: the --config flag, then
// PERCHLINE_CONFIG, then the data dir's canonical agents.yaml when one exists.
// The resolved path is empty when nothing applies.
func resolveConfigPath(cf *commonFlags) string {
	if cf.config != nil && *cf.config != "" {
		return *cf.config
	}
	if v := envOr("PERCHLINE_CONFIG", ""); v != "" {
		return v
	}
	candidate := filepath.Join(*cf.dataDir, "agents.yaml")
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return ""
}

// loadConfigForCommand is the shared "flags -> config file -> parsed config"
// sequence used by every config-aware subcommand. The config file is the init
// source: the passed --config/PERCHLINE_CONFIG wins, otherwise the data dir's
// canonical agents.yaml when one exists. When nothing applies, the command
// fails with its "<command>: --config is required" message.
func loadConfigForCommand(cmdName string, cf *commonFlags) (*perchline.Config, string, error) {
	cfgPath := resolveConfigPath(cf)
	if cfgPath == "" {
		return nil, "", fmt.Errorf("%s: --config is required", cmdName)
	}
	cfg, err := perchline.LoadConfig(cfgPath)
	if err != nil {
		return nil, "", err
	}
	return cfg, cfgPath, nil
}
