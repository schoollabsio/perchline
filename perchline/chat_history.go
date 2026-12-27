package perchline

// Chat history persistence: the turn types, the single <DataDir>/chat.json
// file they live in, and the history → provider-message expansion used by the
// LLM client.
//
// See chat.go for the HTTP/SSE transport, chat_llm.go for the provider client,
// chat_tools.go for tool definitions and dispatch, and chat_session.go for the
// tool loop and compaction.

import (
	"encoding/json"
	"os"
	"path/filepath"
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
