package perchline

// The OpenAI-compatible provider client: the request/response types, the
// outbound call, and the helpers it needs.
//
// The wire types below and the persisted turn types in chat_history.go
// describe the same data (role, content, tool calls, tool results). Every
// conversion between the two lives in the "Conversion" section below, next
// to the types being converted, so neither format is written twice.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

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

// — Conversion between the persisted turn types (chat_history.go) and the
// wire types above. This is the only place either format is produced.

// toWireMessages expands persisted turns into the message list sent to the
// provider: one user message per user turn; an assistant message carrying the
// turn's tool calls, followed by one tool message per tool result.
func toWireMessages(turns []ChatMessage) []openAIMessage {
	var msgs []openAIMessage
	for _, m := range turns {
		if m.Role == "user" {
			msgs = append(msgs, openAIMessage{Role: "user", Content: m.Content})
			continue
		}
		if m.Role == "assistant" {
			msg := openAIMessage{Role: "assistant", Content: m.Content}
			if len(m.ToolCalls) > 0 {
				msg.ToolCalls = toWireToolCalls(m.ToolCalls)
			}
			msgs = append(msgs, msg)
			for _, tr := range m.ToolResults {
				content, _ := json.Marshal(tr.Result)
				msgs = append(msgs, toWireToolMessage(tr.CallID, string(content)))
			}
		}
	}
	return msgs
}

// toWireToolCalls is the wire form of the persisted tool calls of one turn.
func toWireToolCalls(calls []ChatToolCall) []openAIToolCall {
	out := make([]openAIToolCall, 0, len(calls))
	for _, tc := range calls {
		out = append(out, openAIToolCall{
			ID:       tc.ID,
			Type:     "function",
			Function: openAIFunction{Name: tc.Name, Arguments: string(tc.Arguments)},
		})
	}
	return out
}

// toWireToolMessage is the wire form of one tool result: a tool message
// carrying the marshalled result under its call ID.
func toWireToolMessage(callID, content string) openAIMessage {
	return openAIMessage{Role: "tool", ToolCallID: callID, Content: content}
}

// toPersistedToolCall is the persisted form of one wire tool call.
func toPersistedToolCall(tc openAIToolCall) ChatToolCall {
	return ChatToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments)}
}

// toPersistedResult is the persisted form of one executed tool result.
func toPersistedResult(callID, description string, result any) ChatToolResult {
	return ChatToolResult{CallID: callID, Description: description, Result: result}
}

// toPersistedTurn is the persisted turn recorded for one completed assistant
// message: its final content, plus the tool calls and results the turn
// produced.
func toPersistedTurn(msg openAIMessage, calls []ChatToolCall, results []ChatToolResult) ChatMessage {
	return ChatMessage{
		Role:        "assistant",
		Content:     msg.Content,
		ToolCalls:   calls,
		ToolResults: results,
		CreatedAt:   time.Now(),
	}
}

// defaultCompletionTimeout bounds one provider call. Completions arrive in
// one piece (the client is non-streaming), and slow generations — both the
// tool loop and compaction wait on the whole response — can run for minutes,
// so the budget is deliberately long; a short timeout would cut off
// legitimate calls.
const defaultCompletionTimeout = 10 * time.Minute

// chatCompletionRequest is one outbound completion call: the resolved
// provider and its key, the model, and the conversation (plus tool definitions)
// to send.
type chatCompletionRequest struct {
	Provider CustomProvider
	Key      string
	Model    string
	Messages []openAIMessage
	Tools    []chatToolDef
}

// completionClient posts completion requests to a provider and returns the
// reply. It is an interface so the session's tool loop and compaction depend
// on the call, not on the wire mechanism, and tests can inject a fake
// without an httptest server.
type completionClient interface {
	Complete(ctx context.Context, req chatCompletionRequest) (*openAIResponse, error)
}

// httpCompletionClient is the production completionClient: an explicit,
// configurable *http.Client (never http.DefaultClient) speaking the
// OpenAI-compatible wire protocol.
type httpCompletionClient struct {
	hc *http.Client
}

// newHTTPCompletionClient returns the production client, with the documented
// default timeout for LLM calls.
func newHTTPCompletionClient() *httpCompletionClient {
	return &httpCompletionClient{hc: &http.Client{Timeout: defaultCompletionTimeout}}
}

// Complete posts one chat completion request to the provider.
func (c *httpCompletionClient) Complete(ctx context.Context, req chatCompletionRequest) (*openAIResponse, error) {
	endpoint := strings.TrimRight(req.Provider.BaseURL, "/") + "/chat/completions"
	body, err := json.Marshal(openAIRequest{Model: req.Model, Messages: req.Messages, Tools: req.Tools})
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.Provider.AuthHeader {
		httpReq.Header.Set("Authorization", "Bearer "+req.Key)
	} else {
		httpReq.Header.Set("x-api-key", req.Key)
	}
	resp, err := c.hc.Do(httpReq)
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
