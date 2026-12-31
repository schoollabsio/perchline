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
// The domain logic lives on small collaborators (SecretsManager, ConfigSync)
// composed here; Server itself stays lifecycle/orchestration only.
type Server struct {
	opts       Options
	store      Store
	exec       *executor
	piBinary   string
	denoBinary string
	configPath string

	secrets      *SecretsManager
	configSync   *ConfigSync
	jobs         chan Job
	maxConc      int
	sched        *scheduler
	hub          *eventHub
	logCloser    io.Closer
	launcher     ContainerLauncher
	wg           sync.WaitGroup
	running      atomic.Int64
	queued       atomic.Int64
	cancels      map[string]context.CancelFunc
	cancelsMu    sync.Mutex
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
	SeededL int  // Lines created from the file
	SeededP int  // registry entries created from the file
	Skipped bool // the store already held operators or Lines — the file was not applied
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
		jobs:       make(chan Job, 1024), // unbounded in-process queue
		maxConc:    opts.MaxConc,
		hub:        newEventHub(),
		cancels:    map[string]context.CancelFunc{},
		baseURL:    baseURLFor(opts),
	}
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
	close(s.jobs)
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
	s.cancelsMu.Lock()
	cancel := s.cancels[runID]
	s.cancelsMu.Unlock()
	if cancel != nil {
		cancel()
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

// registerCancel tracks a per-job cancel func for a run in flight.
func (s *Server) registerCancel(runID string, cancel context.CancelFunc) {
	s.cancelsMu.Lock()
	defer s.cancelsMu.Unlock()
	s.cancels[runID] = cancel
}

// unregisterCancel drops a run's cancel func after the job ends.
func (s *Server) unregisterCancel(runID string) {
	s.cancelsMu.Lock()
	defer s.cancelsMu.Unlock()
	delete(s.cancels, runID)
}

// Invoke enqueues an operator invocation and returns the reserved run id.
func (s *Server) Invoke(ctx context.Context, operatorID, input, trigger string) (*Run, error) {
	a, err := s.store.GetOperator(ctx, operatorID)
	if err != nil {
		return nil, err
	}
	if a.Deleted() {
		return nil, ErrOperatorNotFound
	}
	if !a.Enabled {
		return nil, ErrOperatorDisabled
	}
	now := time.Now().UTC()
	r := &Run{
		ID:         newID(),
		OperatorID: operatorID,
		Trigger:    trigger,
		Input:      input,
		Status:     StatusPending,
		StartedAt:  &now,
	}
	if err := s.store.InsertRun(ctx, r); err != nil {
		return nil, err
	}
	select {
	case s.jobs <- Job{RunID: r.ID, OperatorID: operatorID, Input: input, Trigger: trigger}:
		s.queued.Add(1)
	default:
		return nil, ErrQueueFull
	}
	return r, nil
}

// InitFromConfig seeds the store from the passed YAML config file. It is the
// ONLY time the file is applied: the passed YAML is an init source, never
// re-applied after boot — the store is authoritative afterward. If the store
// already holds operators or Lines, the file is not applied.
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
	existingLines, err := s.store.ListLines(ctx)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 || len(existingLines) > 0 {
		return &InitResult{Skipped: true}, nil
	}
	res := &InitResult{}
	if err := validateConfigLineGraph(cfg); err != nil {
		return nil, err
	}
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
	for i := range cfg.Lines {
		line := cfg.Lines[i]
		normalizeLine(&line)
		now := time.Now().UTC()
		line.CreatedAt = now
		line.UpdatedAt = now
		line.DeletedAt = nil
		if err := s.store.CreateLine(ctx, &line); err != nil {
			if !errors.Is(err, ErrLineConflict) {
				return nil, err
			}
			// The id is taken by a stored row that ListLines hides: a
			// soft-deleted record from before the restart. Restore that row
			// from the config definition instead of failing startup. A
			// conflict on an ACTIVE row is a real conflict, not a stale
			// soft delete: refuse rather than silently overwrite the stored
			// record.
			stored, gerr := s.store.GetLine(ctx, line.ID)
			if gerr != nil {
				return nil, gerr
			}
			if !stored.Deleted() {
				return nil, err
			}
			stored.Name = line.Name
			stored.Description = line.Description
			stored.Output = line.Output
			stored.LeadOperatorID = line.LeadOperatorID
			stored.ParentLineID = line.ParentLineID
			stored.DeletedAt = nil
			if uerr := s.store.UpdateLine(ctx, stored); uerr != nil {
				return nil, uerr
			}
			res.SeededL++
			continue
		}
		res.SeededL++
	}
	for i := range cfg.Operators {
		def := cfg.Operators[i]
		a := def.Resolve(cfg.Defaults, cfg.Libraries, s.opts.DataDir)
		a.CreatedAt = time.Now().UTC()
		a.UpdatedAt = a.CreatedAt
		err := s.store.CreateOperator(ctx, a)
		if errors.Is(err, ErrOperatorConflict) {
			// The id is taken by a stored row that ListOperators hides: a
			// soft-deleted record from before the restart. Restore that row from
			// the config definition, keeping its original created_at, instead of
			// failing startup — the same rule the Line seeding loop follows. A
			// refused create would otherwise leave the store holding only part of
			// the config, and the next boot would then skip the file entirely. A
			// conflict on an ACTIVE row, though, is a real conflict and not a
			// stale soft delete: refuse rather than silently overwrite the stored
			// record.
			stored, gerr := s.store.GetOperator(ctx, a.ID)
			if gerr != nil {
				return nil, gerr
			}
			if !stored.Deleted() {
				return nil, err
			}
			a.CreatedAt = stored.CreatedAt
			// The resolved definition carries no delete marker, so the restore
			// clears it: an operator seeded from YAML is always active.
			err = s.store.UpdateOperator(ctx, a)
		}
		if err != nil {
			return nil, err
		}
		res.Seeded++
	}
	// Re-check the persisted graph after loading so forward references work and
	// the store remains the final authority (the preflight above prevents invalid
	// YAML graphs from being partially written).
	for i := range cfg.Lines {
		lineID := strings.TrimSpace(cfg.Lines[i].ID)
		line, err := s.store.GetLine(ctx, lineID)
		if err != nil {
			return nil, err
		}
		if err := s.validateLine(ctx, line); err != nil {
			return nil, err
		}
	}
	for i := range cfg.Operators {
		operator, err := s.store.GetOperator(ctx, cfg.Operators[i].ID)
		if err != nil {
			return nil, err
		}
		if err := s.validateOperatorLine(ctx, operator.LineID); err != nil {
			return nil, err
		}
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
