package perchline

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// --- Mutation proposals (phase 2) -------------------------------------------
//
// The assistant may stage a mutation via propose_* tools. Nothing is applied
// until the user clicks Apply in the drawer. Proposals are stored in chat.json
// as pending; approving executes them through the same helper functions the
// /v2 routes use, so validation and side effects are identical.

// Proposal kinds.
const (
	ProposalAgentCreate    = "operator_create"
	ProposalAgentUpdate    = "operator_update"
	ProposalAgentDelete    = "operator_delete"
	ProposalProviderCreate = "provider_create"
	ProposalProviderUpdate = "provider_update"
	ProposalProviderDelete = "provider_delete"
)

// Proposal status values.
const (
	ProposalStatusPending  = "pending"
	ProposalStatusApplied  = "applied"
	ProposalStatusRejected = "rejected"
	ProposalStatusFailed   = "failed"
)

type Proposal struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"` // one of the Proposal* consts
	Target      string          `json:"target"`
	Description string          `json:"description"`
	Body        json.RawMessage `json:"body"` // the exact payload applied on approval (agentIn / agentUpdate / providerIn / providerUpdate)
	CreatedAt   time.Time       `json:"created_at"`
	Status      string          `json:"status"` // pending | applied | rejected | failed
	Error       string          `json:"error,omitempty"`
}

// newProposalID returns a short unique id for a staged proposal.
func newProposalID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "prop_" + hex.EncodeToString(b)
}

// validateProposal checks a freshly-staged proposal without writing anything.
// Returns an error whose message is safe to show the user (no secrets).
func (s *Server) validateProposal(ctx context.Context, p *Proposal) error {
	switch p.Kind {
	case ProposalAgentCreate:
		var in agentIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		a := in.Agent
		a.ID = strings.TrimSpace(a.ID)
		if a.ID == "" {
			return errors.New("operator id is required")
		}
		if a.Schedule != nil {
			if err := ValidateSchedule(a.Schedule); err != nil {
				return err
			}
		}
		registry, err := s.registryFor(ctx)
		if err != nil {
			return err
		}
		if problems := ProviderProblems(registry, a.Provider, a.Model); len(problems) > 0 {
			return errors.New(strings.Join(problems, "; "))
		}
		if err := s.validateDelegateTargets(ctx, a.ID, a.DelegateTargets); err != nil {
			return err
		}
		// An existing, non-deleted agent is allowed (create-or-update), but a
		// soft-deleted agent must not be resurrected.
		if existing, err := s.store.GetAgent(ctx, a.ID); err == nil && existing.Deleted() {
			return fmt.Errorf("operator %q has been deleted", a.ID)
		}
		return nil

	case ProposalAgentUpdate:
		a, err := s.store.GetAgent(ctx, p.Target)
		if err != nil {
			return err
		}
		if a.Deleted() {
			return ErrAgentNotFound
		}
		var in agentUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		if in.Schedule != nil {
			if err := ValidateSchedule(in.Schedule); err != nil {
				return err
			}
		}
		merged := *a
		if in.Provider != nil {
			merged.Provider = *in.Provider
		}
		if in.Model != nil {
			merged.Model = *in.Model
		}
		registry, err := s.registryFor(ctx)
		if err != nil {
			return err
		}
		if problems := ProviderProblems(registry, merged.Provider, merged.Model); len(problems) > 0 {
			return errors.New(strings.Join(problems, "; "))
		}
		if in.DelegateTargets != nil {
			if err := s.validateDelegateTargets(ctx, p.Target, *in.DelegateTargets); err != nil {
				return err
			}
		}
		return nil

	case ProposalAgentDelete:
		a, err := s.store.GetAgent(ctx, p.Target)
		if err != nil {
			return err
		}
		if a.Deleted() {
			return ErrAgentNotFound
		}
		return nil

	case ProposalProviderCreate:
		var in providerIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		in.Name = strings.TrimSpace(in.Name)
		if err := validProviderName(in.Name); err != nil {
			return err
		}
		p := CustomProvider{BaseURL: in.BaseURL, API: in.API, AuthHeader: in.AuthHeader, APIKeyEnv: in.APIKeyEnv, Models: in.Models}
		if problems := ProviderEntryProblems(in.Name, p, ""); len(problems) > 0 {
			return errors.New(strings.Join(problems, "; "))
		}
		return nil

	case ProposalProviderUpdate:
		existing, err := s.store.GetProvider(ctx, p.Target)
		if err != nil {
			return err
		}
		var in providerUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		merged := *existing
		if in.BaseURL != nil {
			merged.BaseURL = *in.BaseURL
		}
		if in.API != nil {
			merged.API = *in.API
		}
		if in.AuthHeader != nil {
			merged.AuthHeader = *in.AuthHeader
		}
		if in.APIKeyEnv != nil {
			merged.APIKeyEnv = *in.APIKeyEnv
		}
		if in.Models != nil {
			merged.Models = *in.Models
		}
		if problems := ProviderEntryProblems(p.Target, merged, ""); len(problems) > 0 {
			return errors.New(strings.Join(problems, "; "))
		}
		return nil

	case ProposalProviderDelete:
		if _, err := s.store.GetProvider(ctx, p.Target); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("unknown proposal kind %q", p.Kind)
}

// executeProposal applies a proposal through the shared mutation helpers.
// The proposal's own validation ran at staging time; this double-checks here.
func (s *Server) executeProposal(ctx context.Context, p Proposal) (any, error) {
	switch p.Kind {
	case ProposalAgentCreate:
		var in agentIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		created, err := s.createAgent(ctx, &in.Agent)
		if err != nil {
			return nil, err
		}
		s.rearmSchedules(ctx)
		s.syncYAMLSnapshot(ctx)
		return map[string]any{"created": created, "operator": agentResponse(&in.Agent)}, nil

	case ProposalAgentUpdate:
		var in agentUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		a, err := s.updateAgent(ctx, p.Target, in, p.Body)
		if err != nil {
			return nil, err
		}
		s.rearmSchedules(ctx)
		s.syncYAMLSnapshot(ctx)
		return map[string]any{"operator": agentResponse(a)}, nil

	case ProposalAgentDelete:
		if err := s.deleteAgent(ctx, p.Target); err != nil {
			return nil, err
		}
		s.rearmSchedules(ctx)
		s.syncYAMLSnapshot(ctx)
		return map[string]any{"deleted": p.Target}, nil

	case ProposalProviderCreate:
		var in providerIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		pv := CustomProvider{BaseURL: in.BaseURL, API: in.API, AuthHeader: in.AuthHeader, APIKeyEnv: in.APIKeyEnv, Models: in.Models}
		if err := s.createProvider(ctx, in.Name, pv); err != nil {
			return nil, err
		}
		s.syncYAMLSnapshot(ctx)
		agents, _ := s.store.ListAgents(ctx, ListOpts{})
		return map[string]any{"provider": providerViewFor(in.Name, pv, agents)}, nil

	case ProposalProviderUpdate:
		var in providerUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		merged, err := s.updateProvider(ctx, p.Target, in)
		if err != nil {
			return nil, err
		}
		s.syncYAMLSnapshot(ctx)
		agents, _ := s.store.ListAgents(ctx, ListOpts{})
		return map[string]any{"provider": providerViewFor(p.Target, *merged, agents)}, nil

	case ProposalProviderDelete:
		if err := s.deleteProvider(ctx, p.Target); err != nil {
			return nil, err
		}
		s.syncYAMLSnapshot(ctx)
		return map[string]any{"deleted": p.Target}, nil
	}
	return nil, fmt.Errorf("unknown proposal kind %q", p.Kind)
}

// stageProposal builds, validates, and stores a proposal from a propose_*
// tool call. It emits a "proposal" SSE event with the stored proposal.
func (s *Server) stageProposal(ctx context.Context, history *ChatHistory, emit func(string, any), kind string, args json.RawMessage) (string, any) {
	var a map[string]any
	_ = json.Unmarshal(args, &a)

	desc, _ := a["description"].(string)
	p := Proposal{Kind: kind, Description: desc, CreatedAt: time.Now().UTC(), Status: ProposalStatusPending}

	switch kind {
	case ProposalAgentCreate:
		agentRaw, ok := a["operator"]
		if !ok {
			return "operator create requires an \"operator\" object", map[string]any{"error": "missing operator"}
		}
		// The tool args shape is {"description": ..., "operator": {...}}; the
		// proposal body is the agentIn payload (the agent fields inline).
		agentBytes, _ := json.Marshal(agentRaw)
		var agent agentIn
		if err := json.Unmarshal(agentBytes, &agent); err != nil {
			return "invalid operator payload: " + err.Error(), map[string]any{"error": err.Error()}
		}
		if strings.TrimSpace(agent.ID) == "" {
			return "operator create requires an operator id", map[string]any{"error": "missing operator id"}
		}
		p.Target = agent.ID
		p.Body = agentBytes

	case ProposalAgentUpdate:
		id, _ := a["id"].(string)
		if strings.TrimSpace(id) == "" {
			return "operator update requires an \"id\"", map[string]any{"error": "missing id"}
		}
		p.Target = id
		fields, ok := a["fields"]
		if !ok {
			return "operator update requires a \"fields\" object", map[string]any{"error": "missing fields"}
		}
		body, _ := json.Marshal(fields)
		p.Body = body

	case ProposalAgentDelete:
		id, _ := a["id"].(string)
		if strings.TrimSpace(id) == "" {
			return "operator delete requires an \"id\"", map[string]any{"error": "missing id"}
		}
		p.Target = id
		p.Body = json.RawMessage("{}")

	case ProposalProviderCreate:
		providerRaw, ok := a["provider"]
		if !ok {
			return "provider create requires a \"provider\" object", map[string]any{"error": "missing provider"}
		}
		body, _ := json.Marshal(providerRaw)
		var prov struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(body, &prov); err != nil || strings.TrimSpace(prov.Name) == "" {
			return "provider create requires a provider with a name", map[string]any{"error": "missing provider name"}
		}
		p.Target = prov.Name
		p.Body = body

	case ProposalProviderUpdate:
		name, _ := a["name"].(string)
		if strings.TrimSpace(name) == "" {
			return "provider update requires a \"name\"", map[string]any{"error": "missing name"}
		}
		p.Target = name
		fields, ok := a["fields"]
		if !ok {
			return "provider update requires a \"fields\" object", map[string]any{"error": "missing fields"}
		}
		body, _ := json.Marshal(fields)
		p.Body = body

	case ProposalProviderDelete:
		name, _ := a["name"].(string)
		if strings.TrimSpace(name) == "" {
			return "provider delete requires a \"name\"", map[string]any{"error": "missing name"}
		}
		p.Target = name
		p.Body = json.RawMessage("{}")

	default:
		return "unknown proposal kind " + kind, map[string]any{"error": "unknown proposal kind"}
	}

	if err := s.validateProposal(ctx, &p); err != nil {
		return "proposal staged but invalid: " + err.Error(), map[string]any{"error": err.Error()}
	}

	// Idempotency: do not stage an identical pending proposal twice.
	for i, existing := range history.Proposals {
		if existing.Kind == p.Kind && existing.Target == p.Target && existing.Status == ProposalStatusPending {
			same, _ := json.Marshal(existing.Body)
			cur, _ := json.Marshal(p.Body)
			if string(same) == string(cur) {
				return fmt.Sprintf("already pending: %s", existing.ID), map[string]any{"id": existing.ID, "description": existing.Description, "status": "pending", "duplicate": true}
			}
			_ = i
		}
	}

	p.ID = newProposalID()
	p.Status = ProposalStatusPending
	p.CreatedAt = time.Now().UTC()
	if p.Description == "" {
		p.Description = defaultProposalDescription(p)
	}
	history.Proposals = append(history.Proposals, p)
	if history.Proposals == nil {
		history.Proposals = []Proposal{}
	}
	emit("proposal", p)
	return fmt.Sprintf("staged proposal %s: %s", p.ID, p.Description), map[string]any{"id": p.ID, "description": p.Description, "status": "pending"}
}

func defaultProposalDescription(p Proposal) string {
	switch p.Kind {
	case ProposalAgentCreate:
		return fmt.Sprintf("Create operator %s", p.Target)
	case ProposalAgentUpdate:
		return fmt.Sprintf("Update operator %s", p.Target)
	case ProposalAgentDelete:
		return fmt.Sprintf("Delete operator %s", p.Target)
	case ProposalProviderCreate:
		return fmt.Sprintf("Create provider %s", p.Target)
	case ProposalProviderUpdate:
		return fmt.Sprintf("Update provider %s", p.Target)
	case ProposalProviderDelete:
		return fmt.Sprintf("Delete provider %s", p.Target)
	}
	return "Mutation proposal"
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
		writeJSON(w, http.StatusOK, map[string]any{"proposal": p})
		return
	}

	if in.Action == "reject" {
		p.Status = ProposalStatusRejected
		h.Proposals[idx] = p
		if err := saveChatHistory(s.opts.DataDir, h); err != nil {
			s.writeAPIError(w, err, "")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"proposal": p})
		return
	}

	result, err := s.executeProposal(r.Context(), p)
	if err != nil {
		p.Status = ProposalStatusFailed
		p.Error = err.Error()
		h.Proposals[idx] = p
		saveChatHistory(s.opts.DataDir, h)
		writeJSON(w, http.StatusOK, map[string]any{"proposal": p, "error": err.Error()})
		return
	}
	p.Status = ProposalStatusApplied
	h.Proposals[idx] = p
	if err := saveChatHistory(s.opts.DataDir, h); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p, "result": result})
}
