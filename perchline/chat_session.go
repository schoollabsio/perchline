package perchline

// The conversation session: provider/model/API-key resolution, the tool-calling
// loop, and compaction. It is deliberately free of HTTP types, so the loop,
// dispatch, and compaction can be exercised without an http.ResponseWriter.
//
// See chat.go for the HTTP/SSE transport, chat_history.go for persistence,
// chat_llm.go for the provider client, and chat_tools.go for tool definitions.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// chatEmit reports one event as it happens. The HTTP/SSE transport supplies the
// implementation; the session itself never touches a ResponseWriter.
type chatEmit func(event string, data any)

// chatSession runs turns of the single-thread chat conversation against a
// server's store and data dir.
type chatSession struct {
	server *Server
}

// newChatSession returns a session bound to a server.
func newChatSession(s *Server) *chatSession {
	return &chatSession{server: s}
}

// chatTarget is the provider, model, and API key one turn runs against.
type chatTarget struct {
	provider CustomProvider
	model    CustomModel
	key      string
}

// resolve picks the provider and model named in the request and returns the key
// the provider expects.
func (cs *chatSession) resolve(ctx context.Context, providerName, modelID string) (chatTarget, error) {
	providers, err := cs.server.store.ListProviders(ctx)
	if err != nil {
		return chatTarget{}, err
	}
	p, ok := providers[providerName]
	if !ok {
		return chatTarget{}, fmt.Errorf("provider %s is not in the registry", providerName)
	}
	var model *CustomModel
	for i := range p.Models {
		if p.Models[i].ID == modelID {
			model = &p.Models[i]
			break
		}
	}
	if model == nil {
		return chatTarget{}, fmt.Errorf("model %s is not in provider %s", modelID, providerName)
	}
	key, ok := cs.server.store.ResolveSecret(ctx, p.APIKeyEnv)
	if !ok || key == "" {
		return chatTarget{}, fmt.Errorf("provider %s has no API key (%s is unset)", providerName, p.APIKeyEnv)
	}
	return chatTarget{provider: p, model: *model, key: key}, nil
}

// run performs one user turn: it resolves the provider and model, runs the tool
// loop, persists the updated history, and reports progress through emit.
func (cs *chatSession) run(ctx context.Context, req chatRequest, emit chatEmit) error {
	chatMu.Lock()
	h := loadChatHistory(cs.server.opts.DataDir)
	chatMu.Unlock()

	emit("start", map[string]any{"provider": req.Provider, "model": req.Model})

	tgt, err := cs.resolve(ctx, req.Provider, req.Model)
	if err != nil {
		emit("error", map[string]any{"message": err.Error()})
		return err
	}

	h.Provider = req.Provider
	h.Model = req.Model
	h.Messages = append(h.Messages, ChatMessage{Role: "user", Content: req.Content, CreatedAt: time.Now()})

	chatMu.Lock()
	_, runErr := cs.runChatTurn(ctx, &h, req, tgt, emit)
	if runErr != nil {
		chatMu.Unlock()
		emit("error", map[string]any{"message": runErr.Error()})
		return runErr
	}
	h.Provider = req.Provider
	h.Model = req.Model
	err = saveChatHistory(cs.server.opts.DataDir, h)
	chatMu.Unlock()
	if err != nil {
		emit("error", map[string]any{"message": "failed to save history: " + err.Error()})
		return err
	}
	return nil
}

// runChatTurn runs the tool-calling loop, streaming events via emit.
func (cs *chatSession) runChatTurn(ctx context.Context, history *ChatHistory, req chatRequest, tgt chatTarget, emit chatEmit) (string, error) {
	cs.maybeCompactHistory(ctx, history, tgt, emit)
	msgs := expandHistory(*history, buildSystemPrompt(req.Page))
	defs := chatToolDefs()

	var allCalls []ChatToolCall
	var allResults []ChatToolResult

	for round := 0; round < 8; round++ {
		resp, err := callChatCompletion(ctx, tgt.provider, tgt.key, tgt.model.ID, msgs, defs)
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
				desc, result := cs.server.executeChatTool(ctx, tc.Function.Name, json.RawMessage(tc.Function.Arguments), history, emit)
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

// historyMessageTokens is the same rough estimate for a persisted turn: the
// message body, its tool calls, and its tool results.
func historyMessageTokens(m ChatMessage) int {
	n := len(m.Content)/4 + 8
	for _, tc := range m.ToolCalls {
		n += len(tc.Name)/4 + len(string(tc.Arguments))/4 + 8
	}
	for _, tr := range m.ToolResults {
		content, _ := json.Marshal(tr.Result)
		n += len(string(content))/4 + 8
	}
	return n
}

// compactionTrigger returns the estimated prompt size at which the history is
// folded into a summary: 80% of the model's context window.
func compactionTrigger(window int) int {
	return int(float64(window) * 0.8)
}

// tailBudgetFor returns the token budget for the verbatim tail kept when the
// history is compacted: the most recent 30% of the context window.
func tailBudgetFor(window int) int {
	return int(float64(window) * 0.3)
}

// tailCutoff returns the index of the first message kept verbatim during
// compaction. It walks backward from the end and stops once the next message
// would overflow the tail budget.
func tailCutoff(msgs []ChatMessage, budget int) int {
	cutoff := len(msgs)
	acc := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		n := historyMessageTokens(msgs[i])
		if acc+n > budget && cutoff < len(msgs) {
			break
		}
		acc += n
		cutoff = i
	}
	return cutoff
}

// maybeCompactHistory summarizes older turns into history.Summary when the
// estimated prompt exceeds 80% of the model's context window. The verbatim
// tail (most recent messages that fit in ~30% of the window) is kept. A
// failure to summarize degrades gracefully — the full history is sent.
func (cs *chatSession) maybeCompactHistory(ctx context.Context, history *ChatHistory, tgt chatTarget, emit chatEmit) {
	window := contextWindowFor(tgt.model)
	trigger := compactionTrigger(window)
	tailBudget := tailBudgetFor(window)
	msgs := expandHistory(*history, "")
	if estimateTokens(msgs) < trigger {
		return
	}

	// Keep the newest messages verbatim that fit into the tail budget.
	tailStart := tailCutoff(history.Messages, tailBudget)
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
	resp, err := callChatCompletion(ctx, tgt.provider, tgt.key, tgt.model.ID, summaryMsgs, nil)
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
