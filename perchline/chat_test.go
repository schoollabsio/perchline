package perchline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests below exercise the chat units directly — persistence, the token
// budget math, the tool loop, and compaction — through the chatSession seam,
// so none of them need an http.ResponseWriter.

// chatTestStore is a Store that implements the read lookups the chat tools
// perform (operators, providers, secrets, runs). Writes and event appending are
// out of scope: the embedded nil interface makes those calls fail loudly
// instead of silently returning nothing.
type chatTestStore struct {
	Store
	providers map[string]CustomProvider
	secrets   map[string]string
}

func (s chatTestStore) ListProviders(ctx context.Context) (map[string]CustomProvider, error) {
	return s.providers, nil
}

func (s chatTestStore) GetProvider(ctx context.Context, name string) (*CustomProvider, error) {
	p, ok := s.providers[name]
	if !ok {
		return nil, ErrProviderNotFound
	}
	return &p, nil
}

func (s chatTestStore) ResolveSecret(ctx context.Context, name string) (string, bool, error) {
	v, ok := s.secrets[name]
	return v, ok && v != "", nil
}

func (s chatTestStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return nil, nil
}

func (s chatTestStore) GetOperator(ctx context.Context, id string) (*Operator, error) {
	return nil, ErrOperatorNotFound
}

func (s chatTestStore) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	out := make([]SecretMeta, 0, len(s.secrets))
	for k := range s.secrets {
		out = append(out, SecretMeta{Name: k, HasManual: true})
	}
	return out, nil
}

func (s chatTestStore) ListRuns(ctx context.Context, _ RunQuery) ([]*Run, error) {
	return nil, nil
}

func (s chatTestStore) GetRun(ctx context.Context, id string) (*Run, error) {
	return nil, ErrRunNotFound
}

// chatReply builds one chat completion response: either a tool call (when
// toolCall is set) or final content.
func chatReply(toolCall, content string) string {
	if toolCall == "" {
		return `{"choices":[{"message":{"role":"assistant","content":` + quoteJSON(content) + `}}]}`
	}
	return `{"choices":[{"message":{"role":"assistant","content":` + quoteJSON(content) +
		`,"tool_calls":[{"id":"call_1","type":"function","function":{"name":` + quoteJSON(toolCall) +
		`,"arguments":"{}"}}]}}]}`
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// recorder collects the events a session emits.
type recorder struct {
	mu     sync.Mutex
	events []string
}

func (r *recorder) emit(event string, _ any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recorder) of(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.events {
		if e == name {
			n++
		}
	}
	return n
}

func TestChatHistoryPersistence(t *testing.T) {
	dir := t.TempDir()

	// A missing file and a corrupt file both read as an empty history.
	if h := loadChatHistory(dir); len(h.Messages) != 0 {
		t.Fatalf("missing file: messages = %d, want 0", len(h.Messages))
	}
	if err := os.WriteFile(chatPath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if h := loadChatHistory(dir); len(h.Messages) != 0 {
		t.Fatalf("corrupt file: messages = %d, want 0", len(h.Messages))
	}

	h := ChatHistory{
		Messages:  []ChatMessage{{Role: "user", Content: "hello", CreatedAt: time.Now()}},
		Provider:  "fake",
		Model:     "tiny",
		Proposals: []Proposal{{ID: "prop_1", Kind: ProposalOperatorCreate, Status: ProposalStatusPending}},
	}
	if err := saveChatHistory(dir, h); err != nil {
		t.Fatal(err)
	}

	got := loadChatHistory(dir)
	if len(got.Messages) != 1 || got.Messages[0].Content != "hello" {
		t.Fatalf("round-trip messages = %+v", got.Messages)
	}
	if got.Provider != "fake" || got.Model != "tiny" {
		t.Fatalf("round-trip provider/model = %q/%q", got.Provider, got.Model)
	}
	if len(got.Proposals) != 1 || got.Proposals[0].ID != "prop_1" {
		t.Fatalf("round-trip proposals = %+v", got.Proposals)
	}
	// The write goes through a temp file that is renamed, never left behind.
	if _, err := os.Stat(chatPath(dir) + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("tmp file left behind (stat err = %v)", err)
	}
}

func TestTokenBudgetHelpers(t *testing.T) {
	t.Run("estimateTokens sums per-message estimates", func(t *testing.T) {
		got := estimateTokens([]openAIMessage{
			{Role: "user", Content: strings.Repeat("a", 40)},
			{Role: "assistant", Content: strings.Repeat("b", 40)},
		})
		if want := 36; got != want { // 40/4+8 = 18 per message
			t.Fatalf("estimateTokens = %d, want %d", got, want)
		}
	})

	t.Run("estimateMessageTokens counts tool calls", func(t *testing.T) {
		m := openAIMessage{Role: "assistant", Content: strings.Repeat("a", 40)}
		m.ToolCalls = []openAIToolCall{{
			ID:       "call_1",
			Type:     "function",
			Function: openAIFunction{Name: "list_operators", Arguments: strings.Repeat("c", 40)},
		}}
		// 18 for the body, plus 14/4 + 40/4 + 8 = 21 for the call: 39 total.
		if want := 39; estimateMessageTokens(m) != want {
			t.Fatalf("estimateMessageTokens = %d, want %d", estimateMessageTokens(m), want)
		}
	})

	t.Run("historyMessageTokens counts tool results too", func(t *testing.T) {
		m := ChatMessage{Role: "assistant", Content: strings.Repeat("a", 40)}
		m.ToolResults = []ChatToolResult{{CallID: "call_1", Description: "done", Result: "ok"}}
		// 18 for the body, plus the marshalled result ("ok" = 4 bytes) at 4/4 + 8
		// = 9: 27 total.
		if want := 27; historyMessageTokens(m) != want {
			t.Fatalf("historyMessageTokens = %d, want %d", historyMessageTokens(m), want)
		}
	})

	t.Run("contextWindowFor defaults for undeclared models", func(t *testing.T) {
		if got := contextWindowFor(CustomModel{}); got != 128000 {
			t.Fatalf("contextWindowFor(undeclared) = %d, want 128000", got)
		}
		if got := contextWindowFor(CustomModel{ContextWindow: 64000}); got != 64000 {
			t.Fatalf("contextWindowFor(declared) = %d, want 64000", got)
		}
	})

	t.Run("budgets are fixed fractions of the window", func(t *testing.T) {
		if got, want := compactionTrigger(100000), 80000; got != want {
			t.Fatalf("compactionTrigger = %d, want %d", got, want)
		}
		if got, want := tailBudgetFor(100000), 30000; got != want {
			t.Fatalf("tailBudgetFor = %d, want %d", got, want)
		}
	})

	t.Run("tailCutoff keeps the newest messages that fit", func(t *testing.T) {
		msgs := []ChatMessage{
			{Role: "user", Content: strings.Repeat("a", 40)},
			{Role: "user", Content: strings.Repeat("b", 40)},
			{Role: "user", Content: strings.Repeat("c", 40)},
		}
		// Each message is 18 tokens, so a budget of 40 fits the two newest
		// (18+18) but not all three.
		if got, want := tailCutoff(msgs, 40), 1; got != want {
			t.Fatalf("tailCutoff = %d, want %d", got, want)
		}
		// A budget too small for a single message still keeps the newest one.
		if got, want := tailCutoff(msgs, 1), 2; got != want {
			t.Fatalf("tailCutoff = %d, want %d", got, want)
		}
		if got := tailCutoff(nil, 100); got != 0 {
			t.Fatalf("tailCutoff(empty) = %d, want 0", got)
		}
	})
}

func TestChatSessionToolLoop(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req openAIRequest
		_ = json.Unmarshal(body, &req)

		mu.Lock()
		n := calls
		calls++
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			// The summarization call carries no tools; it only happens when the
			// history is compacted.
			fmt.Fprint(w, chatReply("", "SUMMARY-TEXT"))
			return
		}
		if n == 0 {
			fmt.Fprint(w, chatReply("get_health", "")) // round 1: call a tool
			return
		}
		fmt.Fprint(w, chatReply("", "done")) // round 2: final answer
	}))
	defer fake.Close()

	// No context window is declared, so the default 128k applies and the turn
	// below is never compacted.
	srv := &Server{opts: Options{DataDir: t.TempDir()}, store: chatTestStore{
		providers: map[string]CustomProvider{"fake": {BaseURL: fake.URL, API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}},
		secrets:   map[string]string{"FAKE_KEY": "sk-test"},
	}}

	rec := &recorder{}
	err := newChatSession(srv).run(context.Background(), chatRequest{
		Provider: "fake",
		Model:    "tiny",
		Content:  "hello",
	}, rec.emit)
	if err != nil {
		t.Fatal(err)
	}

	// The session reports progress but never closes the stream: "done" is the
	// handler's, not the session's.
	if len(rec.events) != 3 || rec.events[0] != "start" || rec.events[1] != "tool" || rec.events[2] != "message" {
		t.Fatalf("events = %v, want [start tool message]", rec.events)
	}
	if rec.of("error") != 0 {
		t.Fatalf("error events = %d, want 0 (%v)", rec.of("error"), rec.events)
	}

	// The tool call and its result are recorded on the assistant turn.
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
	if len(last.ToolCalls) != 1 || last.ToolCalls[0].Name != "get_health" {
		t.Fatalf("tool calls = %+v, want one get_health", last.ToolCalls)
	}
	if len(last.ToolResults) != 1 || last.ToolResults[0].CallID != "call_1" {
		t.Fatalf("tool results = %+v, want one call_1 result", last.ToolResults)
	}
	// The user turn is saved before the assistant runs.
	if len(h.Messages) < 2 || h.Messages[0].Role != "user" || h.Messages[0].Content != "hello" {
		t.Fatalf("first message = %+v, want the user prompt", h.Messages[0])
	}
}

func TestChatSessionToolLoopCap(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req openAIRequest
		_ = json.Unmarshal(body, &req)

		mu.Lock()
		calls++
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		// Every round returns the same tool call, so the loop never finishes.
		fmt.Fprint(w, chatReply("get_health", ""))
	}))
	defer fake.Close()

	srv := &Server{opts: Options{DataDir: t.TempDir()}, store: chatTestStore{
		providers: map[string]CustomProvider{"fake": {BaseURL: fake.URL, API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}},
		secrets:   map[string]string{"FAKE_KEY": "sk-test"},
	}}

	rec := &recorder{}
	if err := newChatSession(srv).run(context.Background(), chatRequest{
		Provider: "fake",
		Model:    "tiny",
		Content:  "hello",
	}, rec.emit); err == nil || !strings.Contains(err.Error(), "8 rounds") {
		t.Fatalf("err = %v, want the 8-round cap", err)
	}
	// A failed turn is not persisted: the error path returns before the write.
	if _, err := os.Stat(chatPath(srv.opts.DataDir)); !os.IsNotExist(err) {
		t.Fatalf("chat.json = %v, want it unwritten after a failed turn", err)
	}
	if got := rec.of("tool"); got != 8 {
		t.Fatalf("tool events = %d, want 8 (one per round)", got)
	}
	if got := rec.of("message"); got != 0 {
		t.Fatalf("message events = %d, want 0 when the cap is hit", got)
	}
}

func TestChatSessionCompaction(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req openAIRequest
		_ = json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			// The summarization call carries no tools.
			fmt.Fprint(w, chatReply("", "SUMMARY-TEXT"))
			return
		}
		fmt.Fprint(w, chatReply("", "ack"))
	}))
	defer fake.Close()

	// A 200-token window puts the trigger at 160 and the tail budget at 60.
	provider := CustomProvider{BaseURL: fake.URL, API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}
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
	newChatSession(srv).maybeCompactHistory(context.Background(), h, tgt, rec.emit)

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
	oldest := h.Messages[0]
	if !strings.Contains(oldest.Content, "message number") {
		t.Fatalf("oldest kept message = %+v, want a user turn", oldest)
	}
}

func TestChatSessionCompactionFailureLeavesHistory(t *testing.T) {
	var mu sync.Mutex
	summaryCalls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req openAIRequest
		_ = json.Unmarshal(body, &req)

		if len(req.Tools) == 0 {
			// The summarization call carries no tools.
			mu.Lock()
			summaryCalls++
			mu.Unlock()
		}
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":"boom"}`)
	}))
	defer fake.Close()

	provider := CustomProvider{BaseURL: fake.URL, API: "openai-completions", APIKeyEnv: "FAKE_KEY", Models: []CustomModel{{ID: "tiny"}}}
	// A 200-token window puts the trigger at 160.
	model := CustomModel{ID: "tiny", ContextWindow: 200}
	tgt := chatTarget{provider: provider, model: model, key: "sk-test"}

	// Ten user turns of ~180 tokens each, well over the 160-token trigger, so
	// the failure path actually reaches the provider.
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
	newChatSession(srv).maybeCompactHistory(context.Background(), h, tgt, rec.emit)

	// The trigger fires, so the provider must have been asked to summarize
	// before the failure left the history untouched.
	if summaryCalls != 1 {
		t.Fatalf("summarization requests = %d, want 1: the failure path must reach the provider", summaryCalls)
	}
	if h.Summary != "" {
		t.Fatalf("summary = %q, want empty after a failed summarization", h.Summary)
	}
	if len(h.Messages) != 10 {
		t.Fatalf("messages = %d, want the history untouched (10)", len(h.Messages))
	}
	if rec.of("compacted") != 0 {
		t.Fatalf("compacted events = %d, want 0 when summarization fails", rec.of("compacted"))
	}
}
