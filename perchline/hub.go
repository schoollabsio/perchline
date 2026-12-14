package perchline

import "sync"

// eventHub fans out new run events to SSE subscribers. It is in-memory only
// and lives for the lifetime of the Server. It is safe for concurrent use.
type eventHub struct {
	mu   sync.Mutex
	subs map[string]map[chan RunEvent]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[string]map[chan RunEvent]struct{})}
}

// subscribe registers a buffered channel for runID and returns it. The caller
// must call unsubscribe to release it.
func (h *eventHub) subscribe(runID string) chan RunEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.subs[runID]
	if m == nil {
		m = make(map[chan RunEvent]struct{})
		h.subs[runID] = m
	}
	ch := make(chan RunEvent, 1024)
	m[ch] = struct{}{}
	return ch
}

// unsubscribe removes a subscriber and cleans up empty run buckets.
func (h *eventHub) unsubscribe(runID string, ch chan RunEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.subs[runID]; m != nil {
		delete(m, ch)
		if len(m) == 0 {
			delete(h.subs, runID)
		}
	}
}

// notify broadcasts an event to every subscriber of runID. It is
// non-blocking: a slow or absent subscriber is skipped so the executor is
// never held up by an SSE client.
func (h *eventHub) notify(runID string, e RunEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[runID] {
		select {
		case ch <- e:
		default:
		}
	}
}

// subscriberCount reports how many SSE clients are listening on a run. Used by
// tests.
func (h *eventHub) subscriberCount(runID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[runID])
}
