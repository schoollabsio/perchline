// Package piadapter wraps the pi sidecar process and its JSONL RPC protocol.
// It owns the process lifecycle, command/response correlation, and the raw event
// stream. It deliberately knows nothing about Perchline's domain: the executor in
// package perchline does the domain work. The protocol vocabulary (the records,
// their fields, and the event-type constants) is owned by piwire, which both
// packages depend on.
//
// Perchline talks to pi in pi's native rpc mode (spawned with `--mode rpc`):
// Perchline sends a single "prompt" command (the user message), then reads a
// stream of agent events off pi's stdout until pi emits a terminal event
// ("agent_settled") or the process exits. Events are passed through raw;
// the domain decodes the fields it cares about. See the pi repo
// (docs/rpc.md) for the wire spec.
package piadapter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/schoollabsio/perchline/piwire"
)

type pendingResult struct {
	resp piwire.Response
	err  error
}

// Client is a single pi session for one invocation. Not safe to reuse
// after the process exits.
type Client struct {
	stdin  io.WriteCloser
	stdout io.Reader

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan pendingResult
	nextID    atomic.Uint64

	events   chan piwire.Event
	exited   chan struct{}
	exitErr  error
	readDone chan struct{}
	waitFn   func() error
	killFn   func() error

	// Wait result caching makes Wait() idempotent (safe to call more than
	// once, e.g. from both a terminal-event path and a cleanup path).
	waitMu  sync.Mutex
	waitErr error
	waited  bool
}

type wireResponse struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
}

// NewWithPipes builds a Client over existing streams (tests, fakes).
// stdin may be nil if only reading events.
func NewWithPipes(stdin io.WriteCloser, stdout io.Reader) *Client {
	c := &Client{
		stdin:    stdin,
		stdout:   stdout,
		pending:  make(map[string]chan pendingResult),
		events:   make(chan piwire.Event, 256),
		exited:   make(chan struct{}),
		readDone: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Events returns pi's raw event stream. It closes when pi exits.
func (c *Client) Events() <-chan piwire.Event { return c.events }

// Exited is closed when the read loop ends. ExitErr reports why, if known.
func (c *Client) Exited() <-chan struct{} { return c.exited }

// GetExitErr returns the process-wait error, if any.
func (c *Client) GetExitErr() error { return c.exitErr }

// SendPrompt sends the prompt command and waits for pi's response envelope.
// The ctx bounds the wait; it does not bound pi's execution.
func (c *Client) SendPrompt(ctx context.Context, p piwire.Prompt) (piwire.Response, error) {
	if p.ID == "" {
		p.ID = fmt.Sprintf("p%d", c.nextID.Add(1))
	}
	p.Type = "prompt"

	ch := make(chan pendingResult, 1)
	c.pendingMu.Lock()
	if c.isClosedLocked() {
		c.pendingMu.Unlock()
		return piwire.Response{}, errors.New("piadapter: sidecar not running")
	}
	c.pending[p.ID] = ch
	c.pendingMu.Unlock()

	if err := c.writeJSON(p); err != nil {
		c.dropPending(p.ID)
		return piwire.Response{}, fmt.Errorf("piadapter: send prompt: %w", err)
	}

	select {
	case res := <-ch:
		return res.resp, res.err
	case <-ctx.Done():
		c.dropPending(p.ID)
		return piwire.Response{}, ctx.Err()
	case <-c.exited:
		return piwire.Response{}, errors.New("piadapter: sidecar exited mid-task")
	}
}

func (c *Client) writeJSON(obj any) error {
	if c.stdin == nil {
		return errors.New("piadapter: no stdin")
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(b)
	return err
}

func (c *Client) dropPending(id string) {
	c.pendingMu.Lock()
	delete(c.pending, id)
	c.pendingMu.Unlock()
}

func (c *Client) isClosedLocked() bool {
	select {
	case <-c.exited:
		return true
	default:
		return false
	}
}

// readLoop decodes JSONL records. Framing: split on '\n' only, strip a
// single trailing '\r' (bufio.ReadBytes complies).
func (c *Client) readLoop() {
	defer close(c.readDone)
	defer close(c.events)
	defer close(c.exited)
	defer c.failAllPending(errors.New("piadapter: sidecar exited"))

	reader := bufio.NewReaderSize(c.stdout, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			line = trimRecord(line)
			if len(line) > 0 {
				c.route(line)
			}
		}
		if err != nil {
			if err != io.EOF {
				c.exitErr = err
			}
			return
		}
	}
}

func trimRecord(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

// route classifies a record as a command response (by id) or an event.
func (c *Client) route(line []byte) {
	var head struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		c.emit(piwire.Event{Type: "malformed_line", Raw: json.RawMessage(strQuote(string(line)))})
		return
	}

	if head.Type == "response" {
		var wr wireResponse
		if err := json.Unmarshal(line, &wr); err != nil {
			c.emit(piwire.Event{Type: "malformed_response", Raw: json.RawMessage(strQuote(string(line)))})
			return
		}
		resp := piwire.Response{ID: wr.ID, Command: wr.Command, Success: wr.Success, Data: wr.Data, Err: wr.Error}
		c.pendingMu.Lock()
		ch, ok := c.pending[wr.ID]
		if ok {
			delete(c.pending, wr.ID)
		}
		c.pendingMu.Unlock()
		if ok {
			ch <- pendingResult{resp: resp}
		}
		return
	}

	c.emit(piwire.Event{Type: head.Type, Raw: json.RawMessage(append([]byte(nil), line...))})
}

func (c *Client) emit(ev piwire.Event) {
	select {
	case c.events <- ev:
	default:
		// Never block the read loop; a full channel means the consumer
		// is wedged. Drop is preferable to deadlock.
	}
}

func (c *Client) failAllPending(err error) {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	for id, ch := range c.pending {
		ch <- pendingResult{err: err}
		delete(c.pending, id)
	}
}

// Kill asks the underlying process to stop immediately, so a run that is being
// cancelled unblocks its event loop. killFn is nil for a client that owns no
// process, where Kill is a no-op.
func (c *Client) Kill() error {
	if c.killFn == nil {
		return nil
	}
	return c.killFn()
}

// Wait blocks until the underlying process exits (if process-backed) and
// returns its exit error. It is idempotent: the process is reaped once.
func (c *Client) Wait() error {
	if c.waitFn == nil {
		<-c.exited
		return nil
	}
	c.waitMu.Lock()
	defer c.waitMu.Unlock()
	if c.waited {
		return c.waitErr
	}
	c.waitErr = c.waitFn()
	c.waited = true
	return c.waitErr
}

// Close terminates the sidecar (if it owns a process) and closes stdin.
func (c *Client) Close() error {
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	return nil
}

func strQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
