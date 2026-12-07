package atc

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	Store        Store             // injectable for tests; defaults to SQLite at <dataDir>/atc.db
	LogDir       string            // if set, structured logs go to <LogDir>/*.jsonl
	Execution    string            // "" | "in-process" | "container"
	Image        string            // base container image (Execution == "container")
	Memory       string            // container memory limit (--memory)
	CPU          string            // container CPU limit (--cpus)
	Network      string            // container network mode (--network)
	DockerBinary string            // docker binary path (default "docker")
	Launcher     ContainerLauncher // injectable for tests
}

// Server is the ATC control tower: store + executor + job queue + scheduler.
type Server struct {
	opts       Options
	store      Store
	exec       *executor
	piBinary   string
	denoBinary string
	configPath string

	jobs      chan Job
	maxConc   int
	sched     *scheduler
	hub       *eventHub
	logCloser io.Closer
	launcher  ContainerLauncher
	wg        sync.WaitGroup
	running   atomic.Int64
	queued    atomic.Int64
}

// Job is one unit of work enqueued for a worker.
type Job struct {
	RunID   string
	AgentID string
	Input   string
	Trigger string
}

// ReloadResult reports what a YAML reload changed.
type ReloadResult struct {
	Loaded   int  `json:"loaded"`
	Upserted int  `json:"upserted"`
	Disabled int  `json:"disabled"` // strict mode: yaml agents removed from DB
	Strict   bool `json:"strict"`
}

// New builds a Server, resolving defaults and opening the store.
func New(opts Options) (*Server, error) {
	if opts.DataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home dir: %w", err)
		}
		opts.DataDir = filepath.Join(home, ".atc")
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
	}
	if opts.LogDir != "" {
		if fl, err := installFileLogger(opts.LogDir); err == nil {
			s.logCloser = fl
		}
	}
	s.exec = &executor{
		dataDir:    opts.DataDir,
		store:      opts.Store,
		piBinary:   opts.PiBinary,
		denoBinary: opts.DenoBinary,
		hub:        s.hub,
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
	return s, nil
}

// Store exposes the underlying store (for tests / CLI).
func (s *Server) Store() Store { return s.store }

// Start launches the worker pool and the scheduler. It returns once workers
// are running; the server keeps running until Stop is called.
func (s *Server) Start(ctx context.Context) error {
	s.startWorkers()
	s.sched.start()
	s.rearmSchedules(ctx)
	if logf != nil {
		logf("atc: started %d workers (datadir=%s)", s.maxConc, s.opts.DataDir)
	}
	return nil
}

// Stop drains the queue and waits for in-flight jobs, then stops the
// scheduler and closes the store.
func (s *Server) Stop() error {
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

// Invoke enqueues an agent invocation and returns the reserved run id.
func (s *Server) Invoke(ctx context.Context, agentID, input, trigger string) (*Run, error) {
	a, err := s.store.GetAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	if !a.Enabled {
		return nil, ErrAgentDisabled
	}
	now := time.Now().UTC()
	r := &Run{
		ID:        newID(),
		AgentID:   agentID,
		Trigger:   trigger,
		Input:     input,
		Status:    StatusPending,
		StartedAt: &now,
	}
	if err := s.store.InsertRun(ctx, r); err != nil {
		return nil, err
	}
	select {
	case s.jobs <- Job{RunID: r.ID, AgentID: agentID, Input: input, Trigger: trigger}:
		s.queued.Add(1)
	default:
		return nil, ErrQueueFull
	}
	return r, nil
}

// Reload re-reads the YAML config (if present) and reconciles agents.
func (s *Server) Reload(ctx context.Context) (*ReloadResult, error) {
	result := &ReloadResult{Strict: s.strict()}
	if s.configPath == "" {
		return result, nil
	}
	cfg, err := LoadConfig(s.configPath)
	if err != nil {
		return nil, err
	}
	result.Loaded = len(cfg.Agents)
	for i := range cfg.Agents {
		def := cfg.Agents[i]
		a := def.Resolve(cfg.Defaults, cfg.Libraries, s.opts.DataDir)
		existing, err := s.store.GetAgent(ctx, a.ID)
		if err != nil {
			if !isNotFound(err) {
				return nil, err
			}
			a.CreatedAt = time.Now().UTC()
			a.UpdatedAt = a.CreatedAt
			if err := s.store.CreateAgent(ctx, a); err != nil {
				return nil, err
			}
		} else {
			a.CreatedAt = existing.CreatedAt
			if err := s.store.UpdateAgent(ctx, a); err != nil {
				return nil, err
			}
		}
		result.Upserted++
	}
	// Strict mode: disable agents present in DB but absent from YAML.
	if s.strict() {
		all, err := s.store.ListAgents(ctx, ListOpts{})
		if err != nil {
			return nil, err
		}
		presence := make(map[string]bool, len(cfg.Agents))
		for i := range cfg.Agents {
			presence[cfg.Agents[i].ID] = true
		}
		for _, a := range all {
			if a.Source != SourceYAML {
				continue
			}
			if !presence[a.ID] {
				a.Enabled = false
				_ = s.store.UpdateAgent(ctx, a)
				result.Disabled++
			}
		}
	}
	s.rearmSchedules(ctx)
	return result, nil
}

func (s *Server) strict() bool {
	if s.configPath == "" {
		return false
	}
	cfg, err := LoadConfig(s.configPath)
	if err != nil {
		return false
	}
	return cfg.Strict
}

func isNotFound(err error) bool {
	return err == ErrAgentNotFound
}

// newID returns a unique run id.
func newID() string { return uuid.NewString() }
