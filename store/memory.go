// Package store persists Perchline operators, runs, and events. It ships two
// implementations: an in-memory store (for `perchline run` and tests) and a
// SQLite store (for the long-lived server). Both implement perchline.Store.
package store

import (
	"sync"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// Memory is an in-memory perchline.Store implementation. Secrets are held
// plaintext in the map — the memory store is a test/CLI double, not a
// durable backing store.
type Memory struct {
	mu        sync.RWMutex
	operators map[string]*perchline.Operator
	providers map[string]perchline.CustomProvider
	runs      map[string]*perchline.Run
	events    map[string][]*perchline.RunEvent
	nextSeq   map[string]int
	runOrder  []string
	secrets   map[string]memorySecret
}

// memorySecret is one name's env/manual values in the in-memory store.
type memorySecret struct {
	env     string
	manual  string
	updated time.Time
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		operators: make(map[string]*perchline.Operator),
		providers: make(map[string]perchline.CustomProvider),
		runs:      make(map[string]*perchline.Run),
		events:    make(map[string][]*perchline.RunEvent),
		nextSeq:   make(map[string]int),
		secrets:   make(map[string]memorySecret),
	}
}

var _ perchline.Store = (*Memory)(nil)
