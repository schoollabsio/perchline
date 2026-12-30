package perchline

// Tool definitions, the system prompt builder, and dispatch: the tools the
// assistant may call, the prompt that describes them, and the handler that
// runs one.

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
		operators, err := s.store.ListOperators(ctx, ListOpts{})
		if err != nil {
			return "failed to list operators: " + err.Error(), map[string]any{"error": err.Error()}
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
	return "unknown tool " + name, map[string]any{"error": "unknown tool"}
}
