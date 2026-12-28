package perchline

// The tests below exercise the completionClient seam directly: the production
// httpCompletionClient against a stub transport (no server), and the chat
// session's tool loop and compaction against an injected fake client (no
// httptest server). The httptest-based tests in chat_test.go keep proving the
// default client works end to end.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- fake completion client ----

type fakeStep struct {
	resp *openAIResponse
	err  error
}

// fakeCompletion is an injected completionClient: it returns the scripted
// responses in order, one per call.
type fakeCompletion struct {
	mu    sync.Mutex
	steps []fakeStep
	sent  []chatCompletionRequest
}

func (f *fakeCompletion) Complete(_ context.Context, req chatCompletionRequest) (*openAIResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := len(f.sent)
	f.sent = append(f.sent, req)
	if i >= len(f.steps) {
		return nil, fmt.Errorf("fakeCompletion: no scripted response for call %d", i+1)
	}
	st := f.steps[i]
	if st.err != nil {
		return nil, st.err
	}
	return st.resp, nil
}

func (f *fakeCompletion) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func (f *fakeCompletion) request(i int) chatCompletionRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[i]
}

// fakeReply parses one of the canned wire bodies produced by chatReply into
// the response type the seam carries.
func fakeReply(t *testing.T, toolCall, content string) *openAIResponse {
	t.Helper()
	var r openAIResponse
	if err := json.Unmarshal([]byte(chatReply(toolCall, content)), &r); err != nil {
		t.Fatalf("parsing fake reply: %v", err)
	}
	return &r
}

// ---- stub transport ----

// stubTransport records the outbound request and returns a canned response, so
// the tests exercise the configured *http.Client directly.
type stubTransport struct {
	status  int
	body    string
	gotAuth string
	gotKey  string
}

func (s *stubTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.gotAuth = r.Header.Get("Authorization")
	s.gotKey = r.Header.Get("x-api-key")
	return &http.Response{
		StatusCode: s.status,
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Header:     make(http.Header),
	}, nil
}

func TestNewHTTPCompletionClient(t *testing.T) {
	c := newHTTPCompletionClient()
	if c == nil || c.hc == nil {
		t.Fatal("newHTTPCompletionClient returned a client with no http.Client")
	}
	if c.hc == http.DefaultClient {
		t.Fatal("the production client must not reuse http.DefaultClient")
	}
	if c.hc.Timeout != defaultCompletionTimeout {
		t.Fatalf("timeout = %v, want %v", c.hc.Timeout, defaultCompletionTimeout)
	}
}

func TestHTTPCompletionClientComplete(t *testing.T) {
	tr := &stubTransport{status: 200, body: chatReply("", "done")}
	c := &httpCompletionClient{hc: &http.Client{Transport: tr}}

	resp, err := c.Complete(context.Background(), chatCompletionRequest{
		Provider: CustomProvider{BaseURL: "http://example.test", APIKeyEnv: "K", AuthHeader: true},
		Key:      "sk-test",
		Model:    "tiny",
		Messages: []openAIMessage{{Role: "user", Content: "hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != "done" {
		t.Fatalf("response = %+v, want one choice with content done", resp)
	}
	if tr.gotAuth != "Bearer sk-test" {
		t.Fatalf("Authorization header = %q, want Bearer sk-test", tr.gotAuth)
	}
	if tr.gotKey != "" {
		t.Fatalf("x-api-key header = %q, want it unset when AuthHeader is true", tr.gotKey)
	}
}

func TestHTTPCompletionClientErrorWrapping(t *testing.T) {
	t.Run("non-2xx surfaces the status and truncated body", func(t *testing.T) {
		body := `{"error":"boom"}`
		tr := &stubTransport{status: 503, body: body}
		c := &httpCompletionClient{hc: &http.Client{Transport: tr}}

		_, err := c.Complete(context.Background(), chatCompletionRequest{
			Provider: CustomProvider{BaseURL: "http://example.test"},
			Model:    "tiny",
		})
		if err == nil || !strings.Contains(err.Error(), "provider returned HTTP 503") {
			t.Fatalf("err = %v, want the 503 status wrapped", err)
		}
		if !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v, want the response body in the message", err)
		}
	})

	t.Run("a long error body is truncated", func(t *testing.T) {
		tr := &stubTransport{status: 500, body: strings.Repeat("x", 500)}
		c := &httpCompletionClient{hc: &http.Client{Transport: tr}}

		_, err := c.Complete(context.Background(), chatCompletionRequest{
			Provider: CustomProvider{BaseURL: "http://example.test"},
			Model:    "tiny",
		})
		if err == nil {
			t.Fatal("expected an error for the 500 status")
		}
		if !strings.HasSuffix(err.Error(), "...") || len(err.Error()) > 500 {
			t.Fatalf("err = %q, want the body truncated with an ellipsis", err.Error())
		}
	})

	t.Run("a malformed body surfaces the parse failure", func(t *testing.T) {
		tr := &stubTransport{status: 200, body: "{not json"}
		c := &httpCompletionClient{hc: &http.Client{Transport: tr}}

		_, err := c.Complete(context.Background(), chatCompletionRequest{
			Provider: CustomProvider{BaseURL: "http://example.test"},
			Model:    "tiny",
		})
		if err == nil || !strings.Contains(err.Error(), "failed to parse provider response: ") {
			t.Fatalf("err = %v, want the parse failure wrapped", err)
		}
	})

	t.Run("an x-api-key provider is authenticated with the header", func(t *testing.T) {
		tr := &stubTransport{status: 200, body: chatReply("", "ok")}
		c := &httpCompletionClient{hc: &http.Client{Transport: tr}}

		_, err := c.Complete(context.Background(), chatCompletionRequest{
			Provider: CustomProvider{BaseURL: "http://example.test"},
			Key:      "sk-test",
			Model:    "tiny",
		})
		if err != nil {
			t.Fatal(err)
		}
		if tr.gotKey != "sk-test" {
			t.Fatalf("x-api-key header = %q, want sk-test", tr.gotKey)
		}
	})
}

// ---- session-level tests through the injected seam ----

func TestChatSessionToolLoopWithFakeClient(t *testing.T) {
	fake := &fakeCompletion{steps: []fakeStep{
		{resp: fakeReply(t, "get_health", "")}, // round 1: call a tool
		{resp: fakeReply(t, "", "done")},       // round 2: final answer
	}}

	// No context window is declared, so the default 128k applies and the turn
	// below is never compacted.
	srv := &Server{opts: Options{DataDir: t.TempDir()}, store: chatTestStore{
		providers: map[string]CustomProvider{"fake": {BaseURL: "http://example.test", API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}},
		secrets:   map[string]string{"FAKE_KEY": "sk-test"},
	}}
	cs := &chatSession{server: srv, client: fake}

	rec := &recorder{}
	err := cs.run(context.Background(), chatRequest{
		Provider: "fake",
		Model:    "tiny",
		Content:  "hello",
	}, rec.emit)
	if err != nil {
		t.Fatal(err)
	}

	// The seam saw two rounds, and the second carried the tool result back.
	if fake.calls() != 2 {
		t.Fatalf("completion calls = %d, want 2", fake.calls())
	}
	second := fake.request(1)
	if len(second.Messages) != 4 {
		t.Fatalf("second request has %d messages, want the system prompt, the user turn, the assistant tool call, and the tool result", len(second.Messages))
	}
	tool := second.Messages[3]
	if tool.Role != "tool" || tool.ToolCallID != "call_1" {
		t.Fatalf("tool message = %+v, want the call_1 result", tool)
	}

	// The session reports progress but never closes the stream: "done" is the
	// client's, not the session's.
	if len(rec.events) != 3 || rec.events[0] != "start" || rec.events[1] != "tool" || rec.events[2] != "message" {
		t.Fatalf("events = %v, want [start tool message]", rec.events)
	}
	if rec.of("error") != 0 {
		t.Fatalf("error events = %d, want 0", rec.of("error"))
	}

	// The tool call and its result are recorded on the persisted assistant turn.
	h := loadChatHistory(srv.opts.DataDir)
	if len(h.Messages) == 0 {
		t.Fatal("no history was saved")
	}
	last := h.Messages[len(h.Messages)-1]
	if last.Role != "assistant" {
		t.Fatalf("last role = %q, want assistant", last.Role)
	}
	if last.Content != "done" {
		t.Fatalf("final content = %q, want done", last.Content)
	}
	if len(last.ToolCalls) != 1 || last.ToolCalls[0].Name != "get_health" || last.ToolCalls[0].ID != "call_1" {
		t.Fatalf("tool calls = %+v, want one get_health call_1", last.ToolCalls)
	}
	if len(last.ToolResults) != 1 || last.ToolResults[0].CallID != "call_1" {
		t.Fatalf("tool results = %+v, want one call_1 result", last.ToolResults)
	}
	// The resolved provider key reached the wire request.
	if first := fake.request(0); first.Key != "sk-test" || first.Model != "tiny" || len(first.Tools) == 0 {
		t.Fatalf("first request = %+v, want the resolved key, model, and tool definitions", first)
	}
}

func TestChatSessionNoChoicesWithFakeClient(t *testing.T) {
	fake := &fakeCompletion{steps: []fakeStep{
		{resp: &openAIResponse{}}, // a reply with no choices at all
	}}

	srv := &Server{opts: Options{DataDir: t.TempDir()}, store: chatTestStore{
		providers: map[string]CustomProvider{"fake": {BaseURL: "http://example.test", API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}},
		secrets:   map[string]string{"FAKE_KEY": "sk-test"},
	}}
	cs := &chatSession{server: srv, client: fake}

	rec := &recorder{}
	err := cs.run(context.Background(), chatRequest{
		Provider: "fake",
		Model:    "tiny",
		Content:  "hello",
	}, rec.emit)
	if err == nil || !strings.Contains(err.Error(), "provider returned no choices") {
		t.Fatalf("err = %v, want the no-choices error", err)
	}
	if rec.of("error") == 0 {
		t.Fatalf("events = %v, want an error event", rec.events)
	}
	// A failed turn is not persisted: the error path returns before the write.
	if _, err := os.Stat(chatPath(srv.opts.DataDir)); !os.IsNotExist(err) {
		t.Fatalf("chat.json = %v, want it unwritten after a failed turn", err)
	}
}

func TestChatSessionCompactionWithFakeClient(t *testing.T) {
	fake := &fakeCompletion{steps: []fakeStep{
		{resp: fakeReply(t, "", "SUMMARY-TEXT")},
	}}

	// A 200-token window puts the trigger at 160 and the tail budget at 60.
	provider := CustomProvider{BaseURL: "http://example.test", API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}
	model := CustomModel{ID: "tiny", ContextWindow: 200}
	tgt := chatTarget{provider: provider, model: model, key: "sk-test"}

	// Ten user turns of ~180 tokens each, well over the trigger.
	h := &ChatHistory{Provider: "fake", Model: "tiny"}
	for i := 0; i < 10; i++ {
		h.Messages = append(h.Messages, ChatMessage{
			Role:      "user",
			Content:   fmt.Sprintf("message number %d — %s", i, strings.Repeat("padding", 20)),
			CreatedAt: time.Now(),
		})
	}

	rec := &recorder{}
	srv := &Server{opts: Options{DataDir: t.TempDir()}, store: chatTestStore{
		providers: map[string]CustomProvider{"fake": provider},
		secrets:   map[string]string{"FAKE_KEY": "sk-test"},
	}}
	cs := &chatSession{server: srv, client: fake}
	cs.maybeCompactHistory(context.Background(), h, tgt, rec.emit)

	// The summarization call carries no tools, and the history is folded.
	if fake.calls() != 1 {
		t.Fatalf("completion calls = %d, want 1", fake.calls())
	}
	if tools := fake.request(0).Tools; len(tools) != 0 {
		t.Fatalf("summarization request tools = %d, want none", len(tools))
	}
	if len(h.Messages) == 0 || len(h.Messages) >= 10 {
		t.Fatalf("messages after compaction = %d, want a strict tail of the 10", len(h.Messages))
	}
	if h.Summary != "SUMMARY-TEXT" {
		t.Fatalf("summary = %q, want SUMMARY-TEXT", h.Summary)
	}
	if rec.of("compacted") != 1 {
		t.Fatalf("compacted events = %d, want 1", rec.of("compacted"))
	}
	// The tail is kept verbatim, newest first.
	newest := h.Messages[len(h.Messages)-1]
	if newest.Role != "user" || !strings.Contains(newest.Content, "message number 9") {
		t.Fatalf("newest message = %+v, want message number 9", newest)
	}
}
