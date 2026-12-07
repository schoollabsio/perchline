package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/schoollabsio/atc/atc"
)

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	ef := &execFlags{}
	ef.add(fs)
	port := fs.String("port", envOr("ATC_PORT", "8080"), "listen port")
	maxConc := fs.Int("max-conc", intOrEnv("ATC_MAX_CONC", 4), "worker pool size")
	logLevel := fs.String("log-level", envOr("ATC_LOG_LEVEL", "info"), "log level")
	atc.SetLogLevel(*logLevel)
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Ensure the data dir exists before opening SQLite (atc.New also
	// creates it, but the store is opened before New).
	if err := os.MkdirAll(*cf.dataDir, 0o755); err != nil {
		return err
	}

	// SQLite store at <dataDir>/atc.db.
	st, err := openServerStore(*cf.dataDir)
	if err != nil {
		return err
	}

	srv, err := atc.New(atc.Options{
		DataDir:      *cf.dataDir,
		ConfigPath:   orATCConfig(cf),
		Listen:       ":" + *port,
		MaxConc:      *maxConc,
		PiBinary:     *cf.piBin,
		DenoBinary:   *cf.denoBin,
		Store:        st,
		LogDir:       filepath.Join(*cf.dataDir, "logs"),
		Execution:    *ef.execution,
		Image:        *ef.image,
		Memory:       *ef.memory,
		CPU:          *ef.cpus,
		Network:      *ef.network,
		DockerBinary: *ef.dockerBin,
	})
	if err != nil {
		return err
	}
	if err := srv.Start(context.Background()); err != nil {
		return err
	}

	// Load YAML agents if a config was provided.
	if cfgPath := orATCConfig(cf); cfgPath != "" {
		if res, err := srv.Reload(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "atc serve: reload: "+err.Error())
		} else {
			fmt.Printf("atc serve: loaded %d agent(s) from %s\n", res.Loaded, cfgPath)
		}
	}

	// Start the HTTP API. Serve runs in the background until shutdown.
	addr := ":" + *port
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: srv.Handler(),
	}
	go func() {
		fmt.Printf("atc serve: listening on %s (%d workers), data dir %s\n", addr, *maxConc, *cf.dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "atc serve: http: "+err.Error())
		}
	}()

	// Wait for SIGINT/SIGTERM, then drain and stop.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	fmt.Fprintln(os.Stderr, "atc serve: shutting down...")

	// Give in-flight HTTP requests a moment to finish, then stop the
	// worker pool (which drains the job queue).
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "atc serve: http shutdown: "+err.Error())
	}
	if err := srv.Stop(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "atc serve: stopped")
	return nil
}

// orATCConfig resolves the config path, falling back to ATC_CONFIG.
func orATCConfig(cf *commonFlags) string {
	if cf.config != nil && *cf.config != "" {
		return *cf.config
	}
	return envOr("ATC_CONFIG", "")
}

func intOrEnv(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}
