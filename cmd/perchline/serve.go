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

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/piadapter"
)

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	ef := &execFlags{}
	ef.add(fs)
	port := fs.String("port", envOr("PERCHLINE_PORT", "8080"), "listen port")
	bind := fs.String("bind", envOr("PERCHLINE_BIND", ":"), "interface to bind to: ':'/empty = all interfaces (default), e.g. '127.0.0.1' = loopback only")
	maxConc := fs.Int("max-conc", intOrEnv("PERCHLINE_MAX_CONC", 4), "worker pool size")
	logLevel := fs.String("log-level", envOr("PERCHLINE_LOG_LEVEL", "info"), "log level")
	dev := fs.Bool("dev", envOr("PERCHLINE_DEV", "false") == "true", "dev mode: enable the component library at /components")
	perchline.SetLogLevel(*logLevel)
	if err := fs.Parse(args); err != nil {
		return err
	}

	// The YAML file is the init source: the passed --config/PERCHLINE_CONFIG wins,
	// otherwise Perchline uses the data dir's canonical agents.yaml when one is
	// present. Either way it is applied ONCE at boot — never afterward. The
	// file is then rewritten from the store on every mutation.
	cfgPath := resolveConfigPath(cf)

	// Ensure the data dir exists before opening SQLite (perchline.New also
	// creates it, but the store is opened before New).
	if err := os.MkdirAll(*cf.dataDir, 0o755); err != nil {
		return err
	}

	// SQLite store at <dataDir>/perchline.db.
	st, err := openServerStore(*cf.dataDir)
	if err != nil {
		return err
	}

	srv, err := perchline.New(perchline.Options{
		DataDir:      *cf.dataDir,
		ConfigPath:   cfgPath,
		Listen:       listenAddr(*bind, *port),
		MaxConc:      *maxConc,
		PiBinary:     *cf.piBin,
		DenoBinary:   *cf.denoBin,
		PiLauncher:   piadapter.Launcher(),
		Store:        st,
		LogDir:       filepath.Join(*cf.dataDir, "logs"),
		Execution:    *ef.execution,
		Image:        *ef.image,
		Memory:       *ef.memory,
		CPU:          *ef.cpus,
		Network:      *ef.network,
		DockerBinary: *ef.dockerBin,
		Dev:          *dev,
	})
	if err != nil {
		return err
	}
	if err := srv.Start(context.Background()); err != nil {
		return err
	}

	// Seed the store from the config file (init source only). The store is
	// authoritative after boot; the file is rewritten from the store on every
	// mutation.
	if cfgPath != "" {
		res, err := srv.InitFromConfig(context.Background())
		if err != nil {
			fmt.Fprintln(os.Stderr, "perchline serve: init: "+err.Error())
		} else if res.Skipped {
			fmt.Printf("perchline serve: store already initialized — ignoring %s\n", cfgPath)
		} else {
			fmt.Printf("perchline serve: initialized %d operator(s) from %s\n", res.Seeded, cfgPath)
		}
	}
	// Seed the secrets table from Perchline's environment. This only covers names
	// with no stored row yet — stored values always win, so a manually-set
	// override is never overwritten by the environment.
	if _, err := srv.SeedSecrets(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "perchline serve: seed secrets: "+err.Error())
	}
	// Keep the data dir's canonical snapshot current (it may not exist yet).
	if _, err := srv.SyncOperatorsFile(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "perchline serve: sync agents.yaml: "+err.Error())
	}

	// Start the HTTP API. Serve runs in the background until shutdown.
	addr := listenAddr(*bind, *port)
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: srv.Handler(),
	}
	go func() {
		fmt.Printf("perchline serve: listening on %s (%d workers), data dir %s\n", addr, *maxConc, *cf.dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "perchline serve: http: "+err.Error())
		}
	}()

	// Wait for SIGINT/SIGTERM, then drain and stop.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	fmt.Fprintln(os.Stderr, "perchline serve: shutting down...")

	// Give in-flight HTTP requests a moment to finish, then stop the
	// worker pool (which drains the job queue).
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "perchline serve: http shutdown: "+err.Error())
	}
	if err := srv.Stop(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "perchline serve: stopped")
	return nil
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

// listenAddr builds the listen address from a bind host and a port. An empty
// bind is equivalent to ":" (all interfaces). A plain host or ":" is joined
// with the port; callers must not pass a pre-joined "host:port" address.
func listenAddr(bind, port string) string {
	if bind == "" || bind == ":" {
		return ":" + port
	}
	return bind + ":" + port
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
