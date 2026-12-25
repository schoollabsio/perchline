package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// terminal statuses mean the run is done; we stop polling on any of these.
var terminal = map[string]bool{
	perchline.StatusOK: true, perchline.StatusError: true, perchline.StatusTimeout: true,
	perchline.StatusMaxRounds: true,
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	rest, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(rest) < 1 {
		return fmt.Errorf("run: operator id required; usage: perchline run <operator-id> [input]")
	}
	operatorID := rest[0]
	input := ""
	if len(rest) > 1 {
		input = rest[1]
	}

	if cf.config == nil || *cf.config == "" {
		return fmt.Errorf("run: --config is required to resolve operator %q", operatorID)
	}
	cfg, err := perchline.LoadConfig(*cf.config)
	if err != nil {
		return err
	}
	def, err := cfg.Operator(operatorID)
	if err != nil {
		return err
	}
	a := def.Resolve(cfg.Defaults, cfg.Libraries, *cf.dataDir)

	// Ephemeral in-memory store: `perchline run` needs no DB.
	st := store.NewMemory()
	if err := st.CreateOperator(context.Background(), a); err != nil {
		return err
	}
	srv, err := perchline.New(perchline.Options{Store: st, PiBinary: *cf.piBin, DenoBinary: *cf.denoBin})
	if err != nil {
		return err
	}
	if err := srv.Start(context.Background()); err != nil {
		return err
	}
	defer srv.Stop()

	// Seed the transient memory store from the environment so the single
	// operator's launch resolves secrets the same way the server does.
	if _, err := srv.SeedSecrets(context.Background()); err != nil {
		return err
	}

	run, err := srv.Invoke(context.Background(), operatorID, input, "cli")
	if err != nil {
		return err
	}

	// Block until the run reaches a terminal status.
	deadline := time.Now().Add(10 * time.Minute)
	for {
		r, err := st.GetRun(context.Background(), run.ID)
		if err != nil {
			return err
		}
		if terminal[r.Status] {
			if r.Output != "" {
				fmt.Print(r.Output)
				if len(r.Output) > 0 && r.Output[len(r.Output)-1] != '\n' {
					fmt.Println()
				}
			}
			if r.Status != perchline.StatusOK {
				if r.Error != "" {
					fmt.Fprintln(os.Stderr, "perchline run: "+r.Error)
				}
				os.Exit(1)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("run: timed out waiting for run %s", run.ID)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
