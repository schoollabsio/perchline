package main

import (
	"flag"
	"os"
	"path/filepath"
)

// commonFlags are the flags shared by serve/run that locate the config,
// data dir, and the pi/deno binaries.
type commonFlags struct {
	config  *string
	dataDir *string
	piBin   *string
	denoBin *string
}

func (c *commonFlags) add(fs *flag.FlagSet) {
	c.config = fs.String("config", envOr("ATC_CONFIG", ""), "path to atc.yaml")
	c.dataDir = fs.String("data-dir", envOr("ATC_DATA_DIR", defaultDataDir()), "ATC data directory (~/.atc)")
	c.piBin = fs.String("pi", envOr("ATC_PI_BINARY", "pi"), "pi binary path or name on PATH")
	c.denoBin = fs.String("deno", envOr("ATC_DENO_BINARY", "deno"), "deno binary path or name on PATH")
}

// parseArgs peels leading positional arguments off args so that flags
// appearing after positionals are still parsed. flag.Parse stops at the
// first non-flag argument, so `atc run <id> --config x` would otherwise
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
		return ".atc"
	}
	return filepath.Join(home, ".atc")
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}
