package perchline

// The HTTP/SSE transport for the AI chat panel: it decodes the request, sets up
// the event stream, and delegates the conversation to a chatSession.
//
// The other chat concerns live in their own files:
//
//	chat_history.go  turn types and the chat.json persistence
//	chat_llm.go      the OpenAI-compatible provider client
//	chat_tools.go    tool definitions and dispatch
//	chat_session.go  provider resolution, the tool loop, and compaction
//	chat_mutate.go   staged proposal execution

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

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

	err = newChatSession(s).run(r.Context(), req, emit)
	if err != nil {
		return
	}
	emit("done", map[string]any{"provider": req.Provider, "model": req.Model})
}
