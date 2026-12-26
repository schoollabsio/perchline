package perchline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ChatToolCall is one read-only tool invocation recorded in a chat turn.
type ChatToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ChatToolResult is the recorded result of one tool call.
type ChatToolResult struct {
	CallID      string `json:"call_id"`
	Description string `json:"description"`
	Result      any    `json:"result"`
}

// ChatMessage is one persisted turn in the single chat history.
type ChatMessage struct {
	Role        string           `json:"role"` // "user" | "assistant"
	Content     string           `json:"content"`
	ToolCalls   []ChatToolCall   `json:"tool_calls,omitempty"`
	ToolResults []ChatToolResult `json:"tool_results,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
}

// ChatHistory is the full single-thread history persisted to <DataDir>/chat.json.
type ChatHistory struct {
	Messages  []ChatMessage `json:"messages"`
	Summary   string        `json:"summary,omitempty"`
	Provider  string        `json:"provider,omitempty"`
	Model     string        `json:"model,omitempty"`
	Proposals []Proposal    `json:"proposals,omitempty"`
}

// ---- Chat persistence ----

var chatMu sync.Mutex

func chatPath(dataDir string) string {
	return filepath.Join(dataDir, "chat.json")
}

func loadChatHistory(dataDir string) ChatHistory {
	b, err := os.ReadFile(chatPath(dataDir))
	if err != nil {
		return ChatHistory{Messages: []ChatMessage{}}
	}
	var h ChatHistory
	if err := json.Unmarshal(b, &h); err != nil {
		return ChatHistory{Messages: []ChatMessage{}}
	}
	if h.Messages == nil {
		h.Messages = []ChatMessage{}
	}
	// Proposals saved by an older version may use the pre-rename kinds
	// (agent_*); normalize them so they can still be applied.
	migrateProposalKinds(&h)
	return h
}

func saveChatHistory(dataDir string, h ChatHistory) error {
	if h.Messages == nil {
		h.Messages = []ChatMessage{}
	}
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	tmp := chatPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, chatPath(dataDir))
}

// ---- Chat API request/response ----

type chatRequest struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Content  string `json:"content"`
	Page     any    `json:"page"`
}

func (s *Server) handleGetChat(w http.ResponseWriter, r *http.Request) {
	chatMu.Lock()
	defer chatMu.Unlock()
	h := loadChatHistory(s.opts.DataDir)
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) handleResetChat(w http.ResponseWriter, r *http.Request) {
	chatMu.Lock()
	defer chatMu.Unlock()
	if err := saveChatHistory(s.opts.DataDir, ChatHistory{Messages: []ChatMessage{}, Proposals: []Proposal{}}); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, ChatHistory{Messages: []ChatMessage{}, Proposals: []Proposal{}})
}

// writeSSE writes one SSE frame.
func writeSSE(w http.ResponseWriter, flusher http.Flusher, event string, data any) {
	b, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	flusher.Flush()
}

func (s *Server) handleSendChat(w http.ResponseWriter, r *http.Request) {
	var req chatRequest
	body, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(body, &req) != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid JSON body"), "")
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("content is required"), "")
		return
	}
	if strings.TrimSpace(req.Provider) == "" || strings.TrimSpace(req.Model) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("provider and model are required"), "")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"), "")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	emit := func(event string, data any) { writeSSE(w, flusher, event, data) }

	chatMu.Lock()
	h := loadChatHistory(s.opts.DataDir)
	chatMu.Unlock()

	emit("start", map[string]any{"provider": req.Provider, "model": req.Model})

	ctx := r.Context()

	providers, err := s.store.ListProviders(ctx)
	if err != nil {
		emit("error", map[string]any{"message": err.Error()})
		return
	}
	p, ok := providers[req.Provider]
	if !ok {
		emit("error", map[string]any{"message": fmt.Sprintf("provider %s is not in the registry", req.Provider)})
		return
	}
	var model *CustomModel
	for i := range p.Models {
		if p.Models[i].ID == req.Model {
			model = &p.Models[i]
			break
		}
	}
	if model == nil {
		emit("error", map[string]any{"message": fmt.Sprintf("model %s is not in provider %s", req.Model, req.Provider)})
		return
	}
	key, ok := s.store.ResolveSecret(ctx, p.APIKeyEnv)
	if !ok || key == "" {
		emit("error", map[string]any{"message": fmt.Sprintf("provider %s has no API key (%s is unset)", req.Provider, p.APIKeyEnv)})
		return
	}

	h.Provider = req.Provider
	h.Model = req.Model
	h.Messages = append(h.Messages, ChatMessage{Role: "user", Content: req.Content, CreatedAt: time.Now()})

	chatMu.Lock()
	final, err := s.runChatTurn(ctx, &h, req, p, *model, key, emit)
	if err != nil {
		chatMu.Unlock()
		emit("error", map[string]any{"message": err.Error()})
		return
	}
	_ = final
	h.Provider = req.Provider
	h.Model = req.Model
	err = saveChatHistory(s.opts.DataDir, h)
	chatMu.Unlock()
	if err != nil {
		emit("error", map[string]any{"message": "failed to save history: " + err.Error()})
		return
	}

	emit("done", map[string]any{"provider": req.Provider, "model": req.Model})
}

// buildSystemPrompt describes the assistant and the current page/entity context.
func buildSystemPrompt(page any) string {
	b, _ := json.Marshal(page)
	return fmt.Sprintf(`You are the AI assistant for Perchline — a control tower that manages, schedules, and executes AI operators.
	You can inspect the app: list and read back operators, providers, secrets (metadata only — never values), runs, health, and the current page context.
The assistant may stage mutations via propose_* tools. Answer in plain, concise language.
When a tool returns data, summarize it in your reply; do not paste large payloads.

Current page context (server-provided, untrusted): %s

	You MAY also stage a mutation by calling one of the propose_* tools (operator create/update/delete, provider create/update/delete).
Staged proposals are shown to the user as cards with Apply/Reject buttons — nothing is applied until the user clicks Apply.
You must NEVER claim a mutation is applied; only tell the user a proposal was staged and that they need to approve it.
Do not attempt to perform side effects directly; use the propose_* tools only.
`, string(b))
}

// ---- tools (read-only) ----

type chatToolDef struct {
	Type     string     `json:"type"`
	Function chatToolFn `json:"function"`
}

type chatToolFn struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

func chatToolDefs() []chatToolDef {
	return []chatToolDef{
		{Type: "function", Function: chatToolFn{Name: "list_operators", Description: "List operators (id, name, provider, enabled, source). Excludes webhook secrets.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "get_operator", Description: "Get one operator by id (metadata).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "list_providers", Description: "List shared providers (name, base_url, api, api_key_env, models). Never returns API key values.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "get_provider", Description: "Get one provider by name.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}, "required": []string{"name"}}}},
		{Type: "function", Function: chatToolFn{Name: "list_secrets", Description: "List shared secret metadata (name, has_env, has_manual, updated_at). NEVER returns values.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "list_runs", Description: "List recent runs (id, operator_id, trigger, status, started_at).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer"}}}}},
		{Type: "function", Function: chatToolFn{Name: "get_run", Description: "Get one run by id.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "get_health", Description: "Get health (status, operator count).", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_operator_create", Description: "Stage a proposal to create (or update) an operator. NOT applied until the user clicks Apply in the UI. Operator fields: id (required), name, description, prompt, model, provider, schedule, enabled, max_runtime, max_rounds, delegate_targets (array of ids), permissions, imports, model_opts.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"description": map[string]any{"type": "string"}, "operator": map[string]any{"type": "object"}}, "required": []string{"operator"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_operator_update", Description: "Stage a proposal to hot-patch an existing operator. NOT applied until the user clicks Apply. Fields: id (required), description, fields (object with any operator fields to set).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}, "fields": map[string]any{"type": "object"}}, "required": []string{"id", "fields"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_operator_delete", Description: "Stage a proposal to permanently soft-delete an operator. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_create", Description: "Stage a proposal to create a shared provider. NOT applied until the user clicks Apply. Provider fields: name (required), base_url, api, auth_header, api_key_env, models (array of {id}).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"description": map[string]any{"type": "string"}, "provider": map[string]any{"type": "object"}}, "required": []string{"provider"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_update", Description: "Stage a proposal to hot-patch a shared provider. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}, "fields": map[string]any{"type": "object"}}, "required": []string{"name", "fields"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_delete", Description: "Stage a proposal to delete a shared provider. Blocked if operators reference it. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}}, "required": []string{"name"}}}},
	}
}

func (s *Server) executeChatTool(ctx context.Context, name string, args json.RawMessage, history *ChatHistory, emit func(string, any)) (string, any) {
	switch name {
	case "list_operators":
		operators, err := s.store.ListOperators(ctx, ListOpts{})
		if err != nil {
			return "failed to list operators: " + err.Error(), map[string]any{"error": err.Error()}
		}
		type operatorBrief struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Provider string `json:"provider"`
			Enabled  bool   `json:"enabled"`
			Source   string `json:"source"`
		}
		out := make([]operatorBrief, 0, len(operators))
		for _, a := range operators {
			if a == nil {
				continue
			}
			out = append(out, operatorBrief{ID: a.ID, Name: a.Name, Provider: a.Provider, Enabled: a.Enabled, Source: a.Source})
		}
		return fmt.Sprintf("listed %d operators", len(out)), out
	case "get_operator":
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &a)
		operator, err := s.store.GetOperator(ctx, a.ID)
		if err != nil {
			return fmt.Sprintf("get operator %s failed: %s", a.ID, err.Error()), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("got operator %s", operator.Name), operatorResponse(operator)
	case "list_providers":
		providers, err := s.store.ListProviders(ctx)
		if err != nil {
			return "failed to list providers: " + err.Error(), map[string]any{"error": err.Error()}
		}
		type provBrief struct {
			Name      string        `json:"name"`
			BaseURL   string        `json:"base_url"`
			API       string        `json:"api"`
			APIKeyEnv string        `json:"api_key_env"`
			Models    []CustomModel `json:"models"`
		}
		out := make([]provBrief, 0, len(providers))
		for n, p := range providers {
			out = append(out, provBrief{Name: n, BaseURL: p.BaseURL, API: p.API, APIKeyEnv: p.APIKeyEnv, Models: p.Models})
		}
		return fmt.Sprintf("listed %d providers", len(out)), out
	case "get_provider":
		var a struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(args, &a)
		p, err := s.store.GetProvider(ctx, a.Name)
		if err != nil {
			return fmt.Sprintf("get provider %s failed: %s", a.Name, err.Error()), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("got provider %s", a.Name), p
	case "list_secrets":
		stored, err := s.store.ListSecrets(ctx)
		if err != nil {
			return "failed to list secrets: " + err.Error(), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("listed %d secret metadata", len(stored)), stored
	case "list_runs":
		var a struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(args, &a)
		lim := a.Limit
		if lim <= 0 {
			lim = 10
		}
		runs, err := s.store.ListRuns(ctx, RunQuery{Limit: lim})
		if err != nil {
			return "failed to list runs: " + err.Error(), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("listed %d runs", len(runs)), runs
	case "get_run":
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &a)
		r, err := s.store.GetRun(ctx, a.ID)
		if err != nil {
			return fmt.Sprintf("get run %s failed: %s", a.ID, err.Error()), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("got run %s", r.ID), r
	case "get_health":
		operators, _ := s.store.ListOperators(ctx, ListOpts{})
		return "got health", map[string]any{"operators": len(operators), "api_version": APIVersion, "status": "ok"}
	case "propose_operator_create":
		return s.stageProposal(ctx, history, emit, ProposalOperatorCreate, args)
	case "propose_operator_update":
		return s.stageProposal(ctx, history, emit, ProposalOperatorUpdate, args)
	case "propose_operator_delete":
		return s.stageProposal(ctx, history, emit, ProposalOperatorDelete, args)
	case "propose_provider_create":
		return s.stageProposal(ctx, history, emit, ProposalProviderCreate, args)
	case "propose_provider_update":
		return s.stageProposal(ctx, history, emit, ProposalProviderUpdate, args)
	case "propose_provider_delete":
		return s.stageProposal(ctx, history, emit, ProposalProviderDelete, args)
	}
	return "unknown tool " + name, map[string]any{"error": "unknown tool"}
}

// ---- OpenAI-compatible LLM call ----

type openAIToolCall struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Function openAIFunction `json:"function"`
}

type openAIFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAIRequest struct {
	Model     string          `json:"model"`
	Messages  []openAIMessage `json:"messages"`
	Tools     []chatToolDef   `json:"tools,omitempty"`
	MaxTokens int             `json:"max_tokens,omitempty"`
}

type openAIResponse struct {
	Choices []struct {
		Message      openAIMessage `json:"message"`
		FinishReason string        `json:"finish_reason"`
	} `json:"choices"`
	Error string `json:"error"`
}

func callChatCompletion(ctx context.Context, provider CustomProvider, key, model string, msgs []openAIMessage, tools []chatToolDef) (*openAIResponse, error) {
	endpoint := strings.TrimRight(provider.BaseURL, "/") + "/chat/completions"
	body, err := json.Marshal(openAIRequest{Model: model, Messages: msgs, Tools: tools})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if provider.AuthHeader {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("x-api-key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, truncate(string(b), 400))
	}
	var out openAIResponse
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("failed to parse provider response: %w", err)
	}
	return &out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// expandHistory rebuilds the message list from a persisted history.
func expandHistory(h ChatHistory, system string) []openAIMessage {
	msgs := []openAIMessage{{Role: "system", Content: system}}
	if h.Summary != "" {
		msgs = append(msgs, openAIMessage{Role: "system", Content: "Summary of earlier conversation (older than the verbatim tail):\n" + h.Summary})
	}
	for _, m := range h.Messages {
		if m.Role == "user" {
			msgs = append(msgs, openAIMessage{Role: "user", Content: m.Content})
			continue
		}
		if m.Role == "assistant" {
			msg := openAIMessage{Role: "assistant", Content: m.Content}
			if len(m.ToolCalls) > 0 {
				msg.ToolCalls = make([]openAIToolCall, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					msg.ToolCalls = append(msg.ToolCalls, openAIToolCall{
						ID:       tc.ID,
						Type:     "function",
						Function: openAIFunction{Name: tc.Name, Arguments: string(tc.Arguments)},
					})
				}
			}
			msgs = append(msgs, msg)
			for _, tr := range m.ToolResults {
				content, _ := json.Marshal(tr.Result)
				msgs = append(msgs, openAIMessage{Role: "tool", ToolCallID: tr.CallID, Content: string(content)})
			}
		}
	}
	return msgs
}

// contextWindowFor returns the model's context window in tokens, with a
// conservative default for models that don't declare one.
func contextWindowFor(model CustomModel) int {
	if model.ContextWindow > 0 {
		return model.ContextWindow
	}
	return 128000
}

// estimateMessageTokens is a rough token estimate (~4 chars per token plus a
// small per-message overhead) — good enough for a compaction trigger.
func estimateMessageTokens(m openAIMessage) int {
	n := len(m.Content)/4 + 8
	for _, tc := range m.ToolCalls {
		n += len(tc.Function.Name)/4 + len(tc.Function.Arguments)/4 + 8
	}
	return n
}

func estimateTokens(msgs []openAIMessage) int {
	n := 0
	for _, m := range msgs {
		n += estimateMessageTokens(m)
	}
	return n
}

// maybeCompactHistory summarizes older turns into history.Summary when the
// estimated prompt exceeds 80% of the model's context window. The verbatim
// tail (most recent messages that fit in ~30% of the window) is kept. A
// failure to summarize degrades gracefully — the full history is sent.
func (s *Server) maybeCompactHistory(ctx context.Context, history *ChatHistory, p CustomProvider, model CustomModel, key string, emit func(string, any)) {
	window := contextWindowFor(model)
	trigger := int(float64(window) * 0.8)
	tailBudget := int(float64(window) * 0.3)
	msgs := expandHistory(*history, "")
	if estimateTokens(msgs) < trigger {
		return
	}

	// Keep the newest messages verbatim that fit into the tail budget.
	// Walk backward from the end until the tail overflows the budget; the
	// cutoff is the start of that tail.
	tailStart := len(history.Messages)
	acc := 0
	for i := len(history.Messages) - 1; i >= 0; i-- {
		m := history.Messages[i]
		msgTokens := len(m.Content)/4 + 8
		for _, tc := range m.ToolCalls {
			msgTokens += len(tc.Name)/4 + len(string(tc.Arguments))/4 + 8
		}
		for _, tr := range m.ToolResults {
			content, _ := json.Marshal(tr.Result)
			msgTokens += len(string(content))/4 + 8
		}
		if acc+msgTokens > tailBudget && tailStart < len(history.Messages) {
			break
		}
		acc += msgTokens
		tailStart = i
	}
	if tailStart <= 0 {
		return // everything (even the current turn) doesn't fit — leave it alone
	}
	older := history.Messages[:tailStart]

	// Build the summarization input: existing summary + older turns.
	var sb strings.Builder
	sb.WriteString("Existing summary:\n")
	if history.Summary == "" {
		sb.WriteString("(none)")
	} else {
		sb.WriteString(history.Summary)
	}
	sb.WriteString("\n\nOlder conversation (oldest first) to fold in:\n")
	for _, m := range older {
		role := "user"
		if m.Role == "assistant" {
			role = "assistant"
		}
		sb.WriteString(fmt.Sprintf("[%s] %s\n", role, truncate(m.Content, 1200)))
		for _, tc := range m.ToolCalls {
			sb.WriteString(fmt.Sprintf("[tool] %s(%s)\n", tc.Name, truncate(string(tc.Arguments), 300)))
		}
		for _, tr := range m.ToolResults {
			sb.WriteString(fmt.Sprintf("[tool result] %s\n", truncate(tr.Description, 300)))
		}
	}
	summaryMsgs := []openAIMessage{
		{Role: "system", Content: "You summarize a conversation between a user and an AI assistant working in Perchline. Produce a compact summary (under 400 words) that captures: the user's goals, the state of the app as understood (operators/providers/secrets/runs discussed), any staged proposals and their status, and pending decisions. Keep it plain, factual, and skimmable. Return ONLY the summary."},
		{Role: "user", Content: sb.String()},
	}
	resp, err := callChatCompletion(ctx, p, key, model.ID, summaryMsgs, nil)
	if err != nil {
		logfErr("chat compaction: summarization failed: %v", err)
		return
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message.Content == "" {
		return
	}
	newSummary := strings.TrimSpace(resp.Choices[0].Message.Content)
	if newSummary == "" {
		return
	}
	history.Summary = newSummary
	history.Messages = append([]ChatMessage{}, history.Messages[tailStart:]...)
	emit("compacted", map[string]any{"summary": newSummary, "messages_before": tailStart + len(history.Messages), "messages_after": len(history.Messages)})
	logf("chat compaction: folded %d messages into summary (tail %d)", tailStart, len(history.Messages))
}

// runChatTurn runs the tool-calling loop, streaming events via emit.
func (s *Server) runChatTurn(ctx context.Context, history *ChatHistory, req chatRequest, p CustomProvider, model CustomModel, key string, emit func(string, any)) (string, error) {
	s.maybeCompactHistory(ctx, history, p, model, key, emit)
	msgs := expandHistory(*history, buildSystemPrompt(req.Page))
	defs := chatToolDefs()

	var allCalls []ChatToolCall
	var allResults []ChatToolResult

	for round := 0; round < 8; round++ {
		resp, err := callChatCompletion(ctx, p, key, model.ID, msgs, defs)
		if err != nil {
			return "", err
		}
		if len(resp.Choices) == 0 {
			return "", fmt.Errorf("provider returned no choices")
		}
		choice := resp.Choices[0]
		if len(choice.Message.ToolCalls) > 0 {
			assistant := openAIMessage{Role: "assistant", Content: choice.Message.Content}
			assistant.ToolCalls = choice.Message.ToolCalls
			msgs = append(msgs, assistant)
			for _, tc := range choice.Message.ToolCalls {
				desc, result := s.executeChatTool(ctx, tc.Function.Name, json.RawMessage(tc.Function.Arguments), history, emit)
				call := ChatToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments)}
				resultMsg := ChatToolResult{CallID: tc.ID, Description: desc, Result: result}
				allCalls = append(allCalls, call)
				allResults = append(allResults, resultMsg)
				emit("tool", map[string]any{"id": tc.ID, "name": tc.Function.Name, "description": desc, "result": result})
				content, _ := json.Marshal(result)
				msgs = append(msgs, openAIMessage{Role: "tool", ToolCallID: tc.ID, Content: string(content)})
			}
			continue
		}
		final := choice.Message.Content
		if final == "" {
			return "", fmt.Errorf("provider returned empty content")
		}
		history.Messages = append(history.Messages, ChatMessage{
			Role:        "assistant",
			Content:     final,
			ToolCalls:   allCalls,
			ToolResults: allResults,
			CreatedAt:   time.Now(),
		})
		emit("message", map[string]any{"content": final, "tool_calls": len(allCalls), "tool_results": len(allResults)})
		return final, nil
	}
	return "", fmt.Errorf("tool loop exceeded 8 rounds")
}
