package perchline

// The chat tools read the operator registry through the same owner as the HTTP
// routes (visibility.go), so the assistant sees exactly what the API sees: an
// operator that is missing or soft-deleted is not found here either. These tests
// pin that on the get_operator tool, the one read tool that returns a whole
// record.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// errToolStoreRead is the infrastructure failure the rule must never read as
// "operator not found".
var errToolStoreRead = errors.New("store read failed")

// toolStoreStub is a Store that serves a fixed operator registry. Writes and the
// rest of the surface are out of scope for the read tools, so the embedded
// interface makes those calls fail loudly instead of silently returning nothing.
type toolStoreStub struct {
	Store
	ops map[string]*Operator
}

func (s toolStoreStub) GetOperator(_ context.Context, id string) (*Operator, error) {
	a, ok := s.ops[id]
	if !ok {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}

// toolResult is the shape the tool hands back: a summary for the model, and the
// payload the tool returns.
type toolResult struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// callGetOperator runs the get_operator tool for the given id and decodes what it
// returned.
func callGetOperator(t *testing.T, srv *Server, id string) (string, toolResult) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	msg, payload := srv.executeChatTool(context.Background(), "get_operator", args, nil, func(string, any) {})
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("encode tool payload: %v", err)
	}
	var out toolResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode tool payload: %v", err)
	}
	return msg, out
}

// TestChatToolGetOperatorHidesSoftDeletedOperator pins the rule on the chat read
// path: an operator the API hides is not readable by the assistant either, and
// an id that was never stored is simply not found.
func TestChatToolGetOperatorHidesSoftDeletedOperator(t *testing.T) {
	deleted := time.Now().UTC()
	st := toolStoreStub{ops: map[string]*Operator{
		"live": {ID: "live", Name: "Live", Prompt: "Summarize", Model: "m", Enabled: true},
		"hidden": {
			ID:        "hidden",
			Name:      "Hidden",
			Prompt:    "Summarize",
			Model:     "m",
			Enabled:   true,
			DeletedAt: &deleted,
		},
	}}
	srv := &Server{store: st}

	// An id that exists and is not deleted resolves, and its record is returned.
	msg, out := callGetOperator(t, srv, "live")
	if msg != "got operator Live" {
		t.Fatalf("message = %q, want %q", msg, "got operator Live")
	}
	if out.Error != "" {
		t.Fatalf("error = %q, want none", out.Error)
	}
	if out.ID != "live" || out.Name != "Live" {
		t.Fatalf("tool returned %+v, want the live operator", out)
	}

	// A soft-deleted id does not resolve: the tool refuses and returns no record.
	msg, out = callGetOperator(t, srv, "hidden")
	if want := "get operator hidden failed: " + ErrOperatorNotFound.Error(); msg != want {
		t.Fatalf("message = %q, want %q", msg, want)
	}
	if out.Error != ErrOperatorNotFound.Error() {
		t.Fatalf("error = %q, want %q", out.Error, ErrOperatorNotFound.Error())
	}
	if out.ID != "" || out.Name != "" {
		t.Fatalf("a deleted operator was returned in full: %+v", out)
	}

	// An id that was never stored does not resolve either.
	msg, out = callGetOperator(t, srv, "ghost")
	if want := "get operator ghost failed: " + ErrOperatorNotFound.Error(); msg != want {
		t.Fatalf("message = %q, want %q", msg, want)
	}
	if out.Error != ErrOperatorNotFound.Error() {
		t.Fatalf("error = %q, want %q", out.Error, ErrOperatorNotFound.Error())
	}
}

// TestChatToolGetOperatorPropagatesStoreFailure pins the other half of the rule:
// an infrastructure failure is a failure, not "operator not found".
func TestChatToolGetOperatorPropagatesStoreFailure(t *testing.T) {
	srv := &Server{store: failingToolStore{err: errToolStoreRead}}
	msg, out := callGetOperator(t, srv, "live")
	if want := "get operator live failed: " + errToolStoreRead.Error(); msg != want {
		t.Fatalf("message = %q, want %q", msg, want)
	}
	if out.Error != errToolStoreRead.Error() {
		t.Fatalf("error = %q, want the store failure", out.Error)
	}
}

// failingToolStore is a Store whose operator read always fails with an ordinary
// error, the way a broken database would.
type failingToolStore struct {
	Store
	err error
}

func (s failingToolStore) GetOperator(context.Context, string) (*Operator, error) {
	return nil, s.err
}
