package perchline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Options configures a Server.
type Options struct {
	DataDir      string
	ConfigPath   string
	Listen       string
	MaxConc      int
	PiBinary     string
	DenoBinary   string
	Store        Store             // injectable for tests; defaults to SQLite at <dataDir>/perchline.db
	LogDir       string            // if set, structured logs go to <LogDir>/*.jsonl
	Execution    string            // "" | "in-process" | "container"
	Image        string            // base container image (Execution == "container")
	Memory       string            // container memory limit (--memory)
	CPU          string            // container CPU limit (--cpus)
	Network      string            // container network mode (--network)
	DockerBinary string            // docker binary path (default "docker")
	Launcher     ContainerLauncher // injectable for tests
	// PiLauncher starts the pi sidecar for the in-process execution path.
	// Nil means the default (piadapter-backed) launcher.
	PiLauncher PiLauncher
	// ReaperInterval is how often the container reaper scans for runs whose
	// status is terminal but whose container is still running (default
	// defaultReaperInterval; a negative value disables the reaper).
	ReaperInterval time.Duration
	Dev            bool // serve the component library at /components (dev mode)
}

// Server is the Perchline control tower: store + executor + job queue + scheduler.
// The domain logic lives on small collaborators (SecretsManager, ConfigSync,
// runQueue) composed here; Server itself stays lifecycle/orchestration only.
type Server struct {
	opts       Options
	store      Store
	exec       *executor
	piBinary   string
	denoBinary string
	configPath string

	secrets      *SecretsManager
	configSync   *ConfigSync
	queue        *runQueue
	maxConc      int
	sched        *scheduler
	hub          *eventHub
	logCloser    io.Closer
	launcher     ContainerLauncher
	wg           sync.WaitGroup
	running      atomic.Int64
	reaperCtx    context.Context
	reaperCancel context.CancelFunc
	baseURL      string // the Perchline server URL the delegate extension reaches
}

// Job is one unit of work enqueued for a worker.
type Job struct {
	RunID      string
	OperatorID string
	Input      string
	Trigger    string
}

// sortedKeys returns the keys of a map in ascending order (for deterministic
// seeding of the provider registry).
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// InitResult reports what a boot-time config seed did (or did not do).
type InitResult struct {
	Seeded  int  // operators created from the file
	SeededP int  // registry entries created from the file
	Skipped bool // the store already held operators — the file was not applied
}

// ReloadResult reports what a manual reload did. Operator content is never
// reconciled from the file — the file is derived FROM the store.
type ReloadResult struct {
	Loaded  int  `json:"loaded"`  // operators written to the canonical snapshot
	Synced  bool `json:"synced"`  // the snapshot file was written
	Skipped bool `json:"skipped"` // snapshot write was refused (e.g. resolved imports)
}

// baseURLFor derives the server's base URL from the listen address. In
// container mode the URL is reached via host.docker.internal so the sandbox
// can call back into the host.
func baseURLFor(opts Options) string {
	host := "127.0.0.1"
	if opts.Execution == "container" {
		host = "host.docker.internal"
	}
	return "http://" + host + ":" + portFromListen(opts.Listen)
}

// portFromListen extracts the port from a listen address (":8080",
// "127.0.0.1:8080") — or "8080" when no port is present.
func portFromListen(listen string) string {
	i := strings.LastIndex(listen, ":")
	if i < 0 {
		return "8080"
	}
	p := listen[i+1:]
	if p == "" {
		return "8080"
	}
	return p
}

// New builds a Server, resolving defaults and opening the store.
func New(opts Options) (*Server, error) {
	if opts.DataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home dir: %w", err)
		}
		opts.DataDir = filepath.Join(home, ".perchline")
	}
	if opts.Listen == "" {
		opts.Listen = ":8080"
	}
	if opts.MaxConc <= 0 {
		opts.MaxConc = 4
	}
	if opts.PiBinary == "" {
		opts.PiBinary = "pi"
	}
	if opts.DenoBinary == "" {
		opts.DenoBinary = "deno"
	}
	if opts.ReaperInterval < 0 {
		opts.ReaperInterval = 0 // explicitly disabled
	} else if opts.ReaperInterval == 0 {
		opts.ReaperInterval = defaultReaperInterval
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, err
	}
	if opts.Store == nil {
		return nil, fmt.Errorf("store is required: construct a store (e.g. store.OpenSQLite) and pass it via Options.Store")
	}

	s := &Server{
		opts:       opts,
		store:      opts.Store,
		piBinary:   opts.PiBinary,
		denoBinary: opts.DenoBinary,
		configPath: opts.ConfigPath,
		maxConc:    opts.MaxConc,
		hub:        newEventHub(),
		baseURL:    baseURLFor(opts),
	}
	// The run queue is the single owner of run creation and enqueue: the
	// in-process job channel is buffered at 1024 (backpressure per Server).
	s.queue = newRunQueue(opts.Store, 1024)
	if opts.LogDir != "" {
		if fl, err := installFileLogger(opts.LogDir); err == nil {
			s.logCloser = fl
		}
	}
	// The pi sidecar launcher is injectable; the default spawns pi in-process.
	piLauncher := opts.PiLauncher
	if piLauncher == nil {
		piLauncher = newPiLauncher()
	}

	s.exec = &executor{
		dataDir:    opts.DataDir,
		store:      opts.Store,
		piBinary:   opts.PiBinary,
		denoBinary: opts.DenoBinary,
		hub:        s.hub,
		pi:         piLauncher,
		baseURL:    s.baseURL,
	}

	// Container execution is opt-in; the default is in-process (spawned pi).
	if opts.Execution == "container" {
		if opts.Image == "" {
			return nil, fmt.Errorf("container execution requires Options.Image")
		}
		if opts.Launcher != nil {
			s.launcher = opts.Launcher
		} else {
			s.launcher = newDockerLauncher(opts.DockerBinary)
		}
	}
	s.sched = newScheduler(s)
	s.secrets = NewSecretsManager(s.store)
	s.configSync = NewConfigSync(s.store, opts.DataDir, s.sched)
	return s, nil
}

// Store exposes the underlying store (for tests / CLI).
func (s *Server) Store() Store { return s.store }

// Start launches the worker pool and the scheduler. It returns once workers
// are running; the server keeps running until Stop is called.
func (s *Server) Start(ctx context.Context) error {
	s.startWorkers()
	s.sched.start()
	s.configSync.rearm(ctx)
	if s.launcher != nil && s.opts.ReaperInterval > 0 {
		s.reaperCtx, s.reaperCancel = context.WithCancel(context.Background())
		go s.reaperLoop(s.reaperCtx)
	}
	if logf != nil {
		logf("perchline: started %d workers (datadir=%s)", s.maxConc, s.opts.DataDir)
	}
	return nil
}

// Stop drains the queue and waits for in-flight jobs, then stops the
// scheduler and closes the store.
func (s *Server) Stop() error {
	if s.reaperCancel != nil {
		s.reaperCancel()
		s.reaperCancel = nil
	}
	s.sched.stop()
	close(s.queue.jobs)
	s.wg.Wait()
	if s.logCloser != nil {
		_ = s.logCloser.Close()
	}
	if c, ok := s.store.(interface{ Close() error }); ok {
		return c.Close()
	}
	return nil
}

// StopRun requests that an in-flight run be stopped. It returns
// ErrRunNotFound if the run does not exist, ErrRunTerminal if the run has
// already reached a terminal state. If the run is still queued (pending,
// not yet picked up), it is marked cancelled and the worker will skip it.
// If the run is in flight, its per-job context is cancelled and the
// executor/container tears down pi (or the container).
func (s *Server) StopRun(ctx context.Context, runID string) error {
	r, err := s.store.GetRun(ctx, runID)
	if err != nil || r == nil {
		return ErrRunNotFound
	}
	if IsTerminalStatus(r.Status) {
		return ErrRunTerminal
	}
	if s.queue.cancelRun(runID) {
		return nil
	}
	// Pending and not yet picked up: mark it cancelled so the worker skips it.
	now := time.Now().UTC()
	r.Status = StatusCancelled
	r.EndedAt = &now
	if r.StartedAt != nil {
		r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
	}
	return s.store.UpdateRun(ctx, r)
}

// Invoke enqueues an operator invocation and returns the reserved run id.
// It is a thin delegation to the run queue — the single owner of the
// run-creation and enqueue rules (see runqueue.go). A rejected invocation
// (queue full) never leaves a run in pending: the queue settles the run to a
// terminal error status and records the drop, and the caller receives
// ErrQueueFull (HTTP 429).
func (s *Server) Invoke(ctx context.Context, operatorID, input, trigger string) (*Run, error) {
	return s.queue.enqueue(ctx, operatorID, input, trigger)
}

// InitFromConfig seeds the store from the passed YAML config file. It is the
// ONLY time the file is applied: the passed YAML is an init source, never
// re-applied after boot — the store is authoritative afterward. If the store
// already holds operators, the file is not applied.
func (s *Server) InitFromConfig(ctx context.Context) (*InitResult, error) {
	if s.configPath == "" {
		return &InitResult{}, nil
	}
	cfg, err := LoadConfig(s.configPath)
	if err != nil {
		return nil, err
	}
	if cfg.Strict {
		logf("perchline: ignoring strict: true — the store is authoritative; the file is never reconciled (init source only)")
	}
	existing, err := s.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		return &InitResult{Skipped: true}, nil
	}
	res := &InitResult{}
	for _, name := range sortedKeys(cfg.Providers) {
		p := cfg.Providers[name]
		if err := s.store.CreateProvider(ctx, name, p); err != nil {
			if errors.Is(err, ErrProviderConflict) {
				continue // defensive: the registry holds an entry already
			}
			return nil, err
		}
		res.SeededP++
	}
	for i := range cfg.Operators {
		def := cfg.Operators[i]
		a := def.Resolve(cfg.Defaults, cfg.Libraries, s.opts.DataDir)
		a.CreatedAt = time.Now().UTC()
		a.UpdatedAt = a.CreatedAt
		if err := s.store.CreateOperator(ctx, a); err != nil {
			return nil, err
		}
		res.Seeded++
	}
	s.configSync.rearm(ctx)
	return res, nil
}

// SyncOperatorsFile is a thin delegation to the ConfigSync collaborator: it
// writes the store's current (non-deleted) operators as the canonical YAML
// snapshot at <dataDir>/agents.yaml and returns the number of operators
// written, or an error. Callers must not fail a mutation when this fails —
// the file is a convenience mirror of the store.
func (s *Server) SyncOperatorsFile(ctx context.Context) (int, error) {
	return s.configSync.OperatorsFile(ctx)
}

// Reload writes the canonical YAML snapshot from the store and re-arms
// schedules, through the ConfigSync collaborator. It never reconciles the
// file back into the store.
func (s *Server) Reload(ctx context.Context) (*ReloadResult, error) {
	res := &ReloadResult{}
	synced, err := s.SyncOperatorsFile(ctx)
	if err != nil {
		// A write failure is reported but must not fail the reload.
		res.Skipped = true
	} else {
		res.Synced = true
		res.Loaded = synced
	}
	s.configSync.rearm(ctx)
	return res, nil
}

// newID returns a unique run id.
func newID() string { return uuid.NewString() }
