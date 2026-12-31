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
	ProposalOperatorCreate = "operator_create"
	ProposalOperatorUpdate = "operator_update"
	ProposalOperatorDelete = "operator_delete"
	ProposalProviderCreate = "provider_create"
	ProposalProviderUpdate = "provider_update"
	ProposalProviderDelete = "provider_delete"
)

// Legacy proposal kinds, written by older versions of the codebase. The
// "agent_*" kinds were renamed to "operator_*", but chat.json survives
// upgrades and may still contain proposals with the old kinds. They are
// mapped to the current values on load so pending proposals keep working.
var legacyProposalKinds = map[string]string{
	"agent_create": ProposalOperatorCreate,
	"agent_update": ProposalOperatorUpdate,
	"agent_delete": ProposalOperatorDelete,
}

// migrateProposalKinds rewrites legacy proposal kinds in a chat history to
// their current equivalents, in place. Unknown kinds are left untouched;
// they fail with "unknown proposal kind" at apply time as before.
func migrateProposalKinds(h *ChatHistory) {
	for i := range h.Proposals {
		if cur, ok := legacyProposalKinds[h.Proposals[i].Kind]; ok {
			h.Proposals[i].Kind = cur
		}
	}
}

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
	Body        json.RawMessage `json:"body"` // the exact payload applied on approval (operatorIn / operatorUpdate / providerIn / providerUpdate)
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
	case ProposalOperatorCreate:
		var in operatorIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		a := in.Operator
		a.ID = strings.TrimSpace(a.ID)
		if a.ID == "" {
			return errors.New("operator id is required")
		}
		// The one id rule, applied before the definition checks, so an id that is
		// both invalid and paired with a bad definition is reported as an id problem.
		if !validOperatorID(a.ID) {
			return errors.New(operatorIDError(a.ID))
		}
		if a.Schedule != nil {
			if err := ValidateSchedule(a.Schedule); err != nil {
				return err
			}
		}
		if err := s.checkOperatorProviderModel(ctx, a.Provider, a.Model); err != nil {
			return err
		}
		if err := s.validateDelegateTargets(ctx, a.ID, a.DelegateTargets); err != nil {
			return err
		}
		// An existing, non-deleted operator is allowed (create-or-update), but a
		// soft-deleted operator must not be resurrected.
		if existing, err := s.store.GetOperator(ctx, a.ID); err == nil && existing.Deleted() {
			return fmt.Errorf("operator %q has been deleted", a.ID)
		}
		return nil

	case ProposalOperatorUpdate:
		// The id the proposal targets is checked against the one id rule before
		// anything touches the store.
		if err := ValidateOperatorID(p.Target); err != nil {
			return err
		}
		a, err := s.store.GetOperator(ctx, p.Target)
		if err != nil {
			return err
		}
		if a.Deleted() {
			return ErrOperatorNotFound
		}
		var in operatorUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return fmt.Errorf("invalid proposal body: %w", err)
		}
		// The merge is owned by mergeOperatorUpdate (including the schedule
		// absent/null probe and its validation) so staging and execution see
		// byte-identical logic.
		merged, err := mergeOperatorUpdate(a, in, p.Body)
		if err != nil {
			return err
		}
		if err := s.checkOperatorProviderModel(ctx, merged.Provider, merged.Model); err != nil {
			return err
		}
		if in.DelegateTargets != nil {
			if err := s.validateDelegateTargets(ctx, p.Target, *in.DelegateTargets); err != nil {
				return err
			}
		}
		return nil

	case ProposalOperatorDelete:
		a, err := s.store.GetOperator(ctx, p.Target)
		if err != nil {
			return err
		}
		if a.Deleted() {
			return ErrOperatorNotFound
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
		if err := providerValidationError(in.Name, newCustomProvider(in)); err != nil {
			return err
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
		merged := mergeProviderUpdate(existing, in)
		if err := providerValidationError(p.Target, merged); err != nil {
			return err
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
	case ProposalOperatorCreate:
		var in operatorIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		created, err := s.createOperator(ctx, &in.Operator)
		if err != nil {
			return nil, err
		}
		s.configSync.AfterMutation(ctx)
		return map[string]any{"created": created, "operator": operatorResponse(&in.Operator)}, nil

	case ProposalOperatorUpdate:
		var in operatorUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		a, err := s.updateOperator(ctx, p.Target, in, p.Body)
		if err != nil {
			return nil, err
		}
		s.configSync.AfterMutation(ctx)
		return map[string]any{"operator": operatorResponse(a)}, nil

	case ProposalOperatorDelete:
		if err := s.deleteOperator(ctx, p.Target); err != nil {
			return nil, err
		}
		s.configSync.AfterMutation(ctx)
		return map[string]any{"deleted": p.Target}, nil

	case ProposalProviderCreate:
		var in providerIn
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		pv := newCustomProvider(in)
		if err := s.createProvider(ctx, in.Name, pv); err != nil {
			return nil, err
		}
		s.configSync.SyncSnapshot(ctx)
		operators, _ := s.store.ListOperators(ctx, ListOpts{})
		return map[string]any{"provider": providerViewFor(in.Name, pv, operators)}, nil

	case ProposalProviderUpdate:
		var in providerUpdate
		if err := json.Unmarshal(p.Body, &in); err != nil {
			return nil, err
		}
		merged, err := s.updateProvider(ctx, p.Target, in)
		if err != nil {
			return nil, err
		}
		s.configSync.SyncSnapshot(ctx)
		operators, _ := s.store.ListOperators(ctx, ListOpts{})
		return map[string]any{"provider": providerViewFor(p.Target, *merged, operators)}, nil

	case ProposalProviderDelete:
		if err := s.deleteProvider(ctx, p.Target); err != nil {
			return nil, err
		}
		s.configSync.SyncSnapshot(ctx)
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
	case ProposalOperatorCreate:
		operatorRaw, ok := a["operator"]
		if !ok {
			return "operator create requires an \"operator\" object", map[string]any{"error": "missing operator"}
		}
		// The tool args shape is {"description": ..., "operator": {...}}; the
		// proposal body is the operatorIn payload (the operator fields inline).
		operatorBytes, _ := json.Marshal(operatorRaw)
		var operator operatorIn
		if err := json.Unmarshal(operatorBytes, &operator); err != nil {
			return "invalid operator payload: " + err.Error(), map[string]any{"error": err.Error()}
		}
		operator.ID = strings.TrimSpace(operator.ID)
		if operator.ID == "" {
			return "operator create requires an operator id", map[string]any{"error": "missing operator id"}
		}
		// The one id rule: an id that the REST routes would reject is rejected
		// here too, before it becomes a proposal target.
		if err := ValidateOperatorID(operator.ID); err != nil {
			return err.Error(), map[string]any{"error": err.Error()}
		}
		p.Target = operator.ID
		p.Body = operatorBytes

	case ProposalOperatorUpdate:
		id, _ := a["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			return "operator update requires an \"id\"", map[string]any{"error": "missing id"}
		}
		// The one id rule, applied to the id the proposal targets.
		if err := ValidateOperatorID(id); err != nil {
			return err.Error(), map[string]any{"error": err.Error()}
		}
		p.Target = id
		fields, ok := a["fields"]
		if !ok {
			return "operator update requires a \"fields\" object", map[string]any{"error": "missing fields"}
		}
		body, _ := json.Marshal(fields)
		p.Body = body

	case ProposalOperatorDelete:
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
	case ProposalOperatorCreate:
		return fmt.Sprintf("Create operator %s", p.Target)
	case ProposalOperatorUpdate:
		return fmt.Sprintf("Update operator %s", p.Target)
	case ProposalOperatorDelete:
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
