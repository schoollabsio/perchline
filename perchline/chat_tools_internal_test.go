package perchline

// chat_tools_internal_test.go pins the read-tool dispatch behavior: the
// get_health result shape on success, and the propagation of a store failure
// through the shared failure envelope.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// failingOperatorStore fails every ListOperators call, simulating a store
// whose read path is down. Any other method call fails loudly on the nil
// embedded interface, as in the external chat tests.
type failingOperatorStore struct {
	Store
	err error
}

func (s failingOperatorStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return nil, s.err
}

// fixedOperatorStore returns a fixed operator list, whatever the query.
type fixedOperatorStore struct {
	Store
	operators []*Operator
}

func (s fixedOperatorStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return s.operators, nil
}

// TestGetHealthSurfacesStoreFailure pins the get_health failure path: when the
// store call fails, the tool result carries the error through the shared
// envelope and no success-shaped result is emitted. A zero count is therefore
// only ever reported when the store call succeeded.
func TestGetHealthSurfacesStoreFailure(t *testing.T) {
	srv := &Server{store: failingOperatorStore{err: errors.New("store offline")}}
	msg, result := srv.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), &ChatHistory{}, func(string, any) {})

	env, ok := result.(toolErrorEnvelope)
	if !ok {
		t.Fatalf("result = %#v, want a toolErrorEnvelope", result)
	}
	if env.Error != "store offline" {
		t.Errorf("envelope error = %q, want %q", env.Error, "store offline")
	}
	if msg != "failed to get health: store offline" {
		t.Errorf("message = %q, want %q", msg, "failed to get health: store offline")
	}
	// The envelope is what the tool loop puts on the wire for the model.
	b, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if string(b) != `{"error":"store offline"}` {
		t.Errorf("marshaled envelope = %s, want {\"error\":\"store offline\"}", b)
	}
}

// TestGetHealthSuccessShape pins the get_health success-path result shape.
func TestGetHealthSuccessShape(t *testing.T) {
	srv := &Server{store: fixedOperatorStore{operators: []*Operator{{ID: "op-1"}, {ID: "op-2"}}}}
	msg, result := srv.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), &ChatHistory{}, func(string, any) {})
	if msg != "got health" {
		t.Errorf("message = %q, want %q", msg, "got health")
	}
	b, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if string(b) != `{"api_version":"v2","operators":2,"status":"ok"}` {
		t.Errorf("result = %s, want {\"api_version\":\"v2\",\"operators\":2,\"status\":\"ok\"}", b)
	}

	// A successful store call with an empty registry reports a zero count; the
	// zero only ever comes from a call that succeeded.
	empty := &Server{store: fixedOperatorStore{operators: nil}}
	_, result = empty.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), &ChatHistory{}, func(string, any) {})
	b, err = json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if string(b) != `{"api_version":"v2","operators":0,"status":"ok"}` {
		t.Errorf("result = %s, want {\"api_version\":\"v2\",\"operators\":0,\"status\":\"ok\"}", b)
	}
}
