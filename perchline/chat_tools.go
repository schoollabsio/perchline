package perchline

// Dispatch: the tools the assistant may call, and the handler that runs one.
// Each case decodes a typed input, calls the shared builders in views.go and
// the store, and reports failures through the single envelope constructor in
// chat_tool_contract.go. The contract the model sees (names, descriptions,
// and parameter schemas) is owned by chat_tool_contract.go.

import (
	"context"
	"encoding/json"
	"fmt"
)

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

func (s *Server) executeChatTool(ctx context.Context, name string, args json.RawMessage, history *ChatHistory, emit func(string, any)) (string, any) {
	switch name {
	case "list_operators":
		operators, err := s.store.ListOperators(ctx, ListOpts{})
		if err != nil {
			return toolFailure("failed to list operators: "+err.Error(), err.Error())
		}
		briefs := operatorBriefs(operators)
		return fmt.Sprintf("listed %d operators", len(briefs)), briefs
	case "get_operator":
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &a)
		operator, err := s.store.GetOperator(ctx, a.ID)
		if err != nil {
			return toolFailure(fmt.Sprintf("get operator %s failed: %s", a.ID, err.Error()), err.Error())
		}
		return fmt.Sprintf("got operator %s", operator.Name), operatorResponse(operator)
	case "list_providers":
		providers, err := s.store.ListProviders(ctx)
		if err != nil {
			return toolFailure("failed to list providers: "+err.Error(), err.Error())
		}
		return fmt.Sprintf("listed %d providers", len(providers)), provBriefs(providers)
	case "get_provider":
		var a struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(args, &a)
		p, err := s.store.GetProvider(ctx, a.Name)
		if err != nil {
			return toolFailure(fmt.Sprintf("get provider %s failed: %s", a.Name, err.Error()), err.Error())
		}
		return fmt.Sprintf("got provider %s", a.Name), p
	case "list_secrets":
		stored, err := s.store.ListSecrets(ctx)
		if err != nil {
			return toolFailure("failed to list secrets: "+err.Error(), err.Error())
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
			return toolFailure("failed to list runs: "+err.Error(), err.Error())
		}
		return fmt.Sprintf("listed %d runs", len(runs)), runs
	case "get_run":
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &a)
		r, err := s.store.GetRun(ctx, a.ID)
		if err != nil {
			return toolFailure(fmt.Sprintf("get run %s failed: %s", a.ID, err.Error()), err.Error())
		}
		return fmt.Sprintf("got run %s", r.ID), r
	case "get_health":
		operators, err := s.store.ListOperators(ctx, ListOpts{})
		if err != nil {
			return toolFailure("failed to get health: "+err.Error(), err.Error())
		}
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
	return toolFailure("unknown tool "+name, "unknown tool")
}
