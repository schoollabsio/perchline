package perchline

// The HTTP/SSE transport for the AI chat panel: the four /v2/chat* route
// handlers, the SSE writer, and the request and response types they share.
// The approve handler lives here with the other three, so every route's
// decode, lock, and write sequence sits in one file.
//
// The other chat concerns live in their own files:
//
//	chat_history.go  turn types and the chat.json persistence
//	chat_llm.go      the OpenAI-compatible provider client
//	chat_tools.go    tool definitions and dispatch
//	chat_session.go  provider resolution, the tool loop, and compaction
//	chat_mutate.go   the proposal domain: staging, validation, and execution
//
// Only this file and the outbound client in chat_llm.go import net/http; no
// domain file sees an http.ResponseWriter.

import (
	"encoding/json"
	"errors"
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

// proposalView is the approve route's response body: the proposal in its
// current state, plus the execution result or error when one occurred. The two
// optional fields are omitted when empty, so an already-applied proposal and a
// failed execution stay distinguishable on the wire.
type proposalView struct {
	Proposal Proposal `json:"proposal"`
	Error    string   `json:"error,omitempty"`
	Result   any      `json:"result,omitempty"`
}

// proposalResponse builds the approve route's response body, so the four
// response sites do not each hand-write the shape.
func proposalResponse(p Proposal, result any, errMsg string) proposalView {
	return proposalView{Proposal: p, Error: errMsg, Result: result}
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

	flusher, ok := writeSSEHeaders(w, "")
	if !ok {
		return
	}
	w.WriteHeader(http.StatusOK)

	emit := func(event string, data any) { writeSSE(w, flusher, event, data) }

	err = newChatSession(s).run(r.Context(), req, emit)
	if err != nil {
		return
	}
	emit("done", map[string]any{"provider": req.Provider, "model": req.Model})
}

// handleApproveProposal applies (or rejects) a staged proposal.
// POST /v2/chat/approve { proposal_id, action: "apply" | "reject" }
func (s *Server) handleApproveProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProposalID string `json:"proposal_id"`
		Action     string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	if in.Action != "apply" && in.Action != "reject" {
		writeErr(w, http.StatusBadRequest, errors.New("action must be 'apply' or 'reject'"), "")
		return
	}

	chatMu.Lock()
	defer chatMu.Unlock()
	h := loadChatHistory(s.opts.DataDir)
	var idx int = -1
	for i, p := range h.Proposals {
		if p.ID == in.ProposalID {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeErr(w, http.StatusNotFound, errors.New("proposal not found"), "")
		return
	}
	p := h.Proposals[idx]
	if p.Status != ProposalStatusPending {
		// Idempotent: already applied/rejected/failed — report current state.
		writeJSON(w, http.StatusOK, proposalResponse(p, nil, ""))
		return
	}

	if in.Action == "reject" {
		p.Status = ProposalStatusRejected
		h.Proposals[idx] = p
		if err := saveChatHistory(s.opts.DataDir, h); err != nil {
			s.writeAPIError(w, err, "")
			return
		}
		writeJSON(w, http.StatusOK, proposalResponse(p, nil, ""))
		return
	}

	result, err := s.executeProposal(r.Context(), p)
	if err != nil {
		p.Status = ProposalStatusFailed
		p.Error = err.Error()
		h.Proposals[idx] = p
		saveChatHistory(s.opts.DataDir, h)
		writeJSON(w, http.StatusOK, proposalResponse(p, nil, err.Error()))
		return
	}
	p.Status = ProposalStatusApplied
	h.Proposals[idx] = p
	if err := saveChatHistory(s.opts.DataDir, h); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, proposalResponse(p, result, ""))
}
