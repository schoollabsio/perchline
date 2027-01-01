package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// defaultBindHost is the interface the API binds to when --bind is not given.
// The API carries a shared token but no per-user isolation, so the safe default is
// loopback only; an operator who needs a reachable API has to ask for one
// explicitly (e.g. --bind 0.0.0.0) and terminate TLS themselves.
const defaultBindHost = "127.0.0.1"

// defaultPort is the port the API listens on when --port is not given.
const defaultPort = "8080"

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cf := &commonFlags{}
	cf.add(fs)
	ef := &execFlags{}
	ef.add(fs)
	port := fs.String("port", envOr("PERCHLINE_PORT", defaultPort), "listen port")
	bind := fs.String("bind", envOr("PERCHLINE_BIND", defaultBindHost), "interface to bind to: '127.0.0.1' = loopback only (default), '0.0.0.0' = all interfaces, or a specific address")
	apiToken := fs.String("api-token", envOr("PERCHLINE_API_TOKEN", ""), "shared API token for the /v2 API (Bearer). Empty falls back to the token file in the data dir, created 0600 on first start")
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
		APIToken:     *apiToken,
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
	// Warn before the listener opens: an address that is not loopback means the API
	// answers on every interface over plain HTTP, with no origin check.
	warnIfExposed(addr, os.Stderr)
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

// listenAddr builds the listen address from a bind host and a port. An absent bind
// means loopback, the safe default: the API carries a shared token but no
// per-user isolation, so it must not answer on every interface unless an operator
// asks for that explicitly. An explicit non-loopback value (a wildcard address, a
// routable address, or a hostname) is still accepted: an operator who needs a
// reachable API has to be able to ask for one.
func listenAddr(bind, port string) string {
	if bind == "" {
		bind = defaultBindHost
	}
	if port == "" {
		port = defaultPort
	}
	// ":" is this tool's long-standing sentinel for "every interface". Write it as
	// the IPv6 wildcard "::", which Go binds on every interface (IPv4 included on a
	// dual-stack host).
	if bind == ":" {
		bind = "::"
	}
	// An IPv6 literal has to be bracketed to be a valid listen address: "[::]:8080"
	// parses, while "::" + ":" + "8080" joined naively does not.
	if strings.Contains(bind, ":") && !strings.HasPrefix(bind, "[") {
		return "[" + bind + "]:" + port
	}
	return bind + ":" + port
}

// hostPart returns the host of a listen address, with any IPv6 brackets removed.
// A bare ":port" has an empty host, and an IPv6 literal carries its own colons,
// so the host is everything before the LAST colon.
func hostPart(addr string) string {
	host := addr
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		host = addr[:i]
	}
	return strings.Trim(host, "[]")
}

// isLoopbackHost reports whether a listen host keeps the API on the local machine.
// Only the loopback addresses and "localhost" qualify. "" (the bare ":port" form)
// and the wildcard addresses bind on every interface, which is the widest possible
// exposure, and are never loopback.
func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]"))) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// warnIfExposed prints a warning on stderr when the resolved listen address is not
// loopback: the API serves plain HTTP with no origin check, so exposing it on
// every interface hands every other process on the host — and any container that
// can route to the host — full control of the instance.
func warnIfExposed(addr string, stderr io.Writer) {
	host := hostPart(addr)
	if isLoopbackHost(host) {
		return
	}
	fmt.Fprintf(stderr, "perchline serve: WARNING: the API is exposed on every interface (%s).\n", displayHost(host))
	fmt.Fprintln(stderr, "perchline serve: anyone who can reach this port can read, change, and run everything in this instance, including the provider keys held in its secret store.")
	fmt.Fprintln(stderr, "perchline serve: bind to 127.0.0.1 (the default) or put the API behind a TLS-terminating reverse proxy.")
}

// displayHost names a listen host in the warning, or "*" for the bare ":port" form
// that binds on every interface.
func displayHost(host string) string {
	if host == "" {
		return "*"
	}
	return host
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
