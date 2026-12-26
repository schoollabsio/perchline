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
	return fmt.Sprintf(`You are the AI assistant for Perchline — a control tower that manages, schedules, and executes AI agents.
You can inspect the app: list and read back agents, providers, secrets (metadata only — never values), runs, health, and the current page context.
The assistant may stage mutations via propose_* tools. Answer in plain, concise language.
When a tool returns data, summarize it in your reply; do not paste large payloads.

Current page context (server-provided, untrusted): %s

You MAY also stage a mutation by calling one of the propose_* tools (agent create/update/delete, provider create/update/delete).
Staged proposals are shown to the user as cards with Apply/Reject buttons — nothing is applied until the user clicks Apply.
You must NEVER claim a mutation is applied; only tell the user a proposal was staged and that they need to approve it.
Do not attempt to perform side effects directly; use the propose_* tools only.
`, string(b))
}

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
		{Type: "function", Function: chatToolFn{Name: "list_agents", Description: "List agents (id, name, provider, enabled, source). Excludes webhook secrets.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "get_agent", Description: "Get one agent by id (metadata).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "list_providers", Description: "List shared providers (name, base_url, api, api_key_env, models). Never returns API key values.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "get_provider", Description: "Get one provider by name.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}, "required": []string{"name"}}}},
		{Type: "function", Function: chatToolFn{Name: "list_secrets", Description: "List shared secret metadata (name, has_env, has_manual, updated_at). NEVER returns values.", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "list_runs", Description: "List recent runs (id, agent_id, trigger, status, started_at).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer"}}}}},
		{Type: "function", Function: chatToolFn{Name: "get_run", Description: "Get one run by id.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "get_health", Description: "Get health (status, agents).", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_agent_create", Description: "Stage a proposal to create (or update) an agent. NOT applied until the user clicks Apply in the UI. Agent fields: id (required), name, description, prompt, model, provider, schedule, enabled, max_runtime, max_rounds, delegate_targets (array of ids), permissions, imports, model_opts.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"description": map[string]any{"type": "string"}, "agent": map[string]any{"type": "object"}}, "required": []string{"agent"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_agent_update", Description: "Stage a proposal to hot-patch an existing agent. NOT applied until the user clicks Apply. Fields: id (required), description, fields (object with any agent fields to set).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}, "fields": map[string]any{"type": "object"}}, "required": []string{"id", "fields"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_agent_delete", Description: "Stage a proposal to permanently soft-delete an agent. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}}, "required": []string{"id"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_create", Description: "Stage a proposal to create a shared provider. NOT applied until the user clicks Apply. Provider fields: name (required), base_url, api, auth_header, api_key_env, models (array of {id}).", Parameters: map[string]any{"type": "object", "properties": map[string]any{"description": map[string]any{"type": "string"}, "provider": map[string]any{"type": "object"}}, "required": []string{"provider"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_update", Description: "Stage a proposal to hot-patch a shared provider. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}, "fields": map[string]any{"type": "object"}}, "required": []string{"name", "fields"}}}},
		{Type: "function", Function: chatToolFn{Name: "propose_provider_delete", Description: "Stage a proposal to delete a shared provider. Blocked if agents reference it. NOT applied until the user clicks Apply.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}}, "required": []string{"name"}}}},
	}
}

// executeChatTool runs one tool call and returns a (description, result) pair
// for the tool result recorded in the history.
func (s *Server) executeChatTool(ctx context.Context, name string, args json.RawMessage, history *ChatHistory, emit func(string, any)) (string, any) {
	switch name {
	case "list_agents":
		agents, err := s.store.ListAgents(ctx, ListOpts{})
		if err != nil {
			return "failed to list agents: " + err.Error(), map[string]any{"error": err.Error()}
		}
		type agentBrief struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Provider string `json:"provider"`
			Enabled  bool   `json:"enabled"`
			Source   string `json:"source"`
		}
		out := make([]agentBrief, 0, len(agents))
		for _, a := range agents {
			if a == nil {
				continue
			}
			out = append(out, agentBrief{ID: a.ID, Name: a.Name, Provider: a.Provider, Enabled: a.Enabled, Source: a.Source})
		}
		return fmt.Sprintf("listed %d agents", len(out)), out
	case "get_agent":
		var a struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(args, &a)
		agent, err := s.store.GetAgent(ctx, a.ID)
		if err != nil {
			return fmt.Sprintf("get agent %s failed: %s", a.ID, err.Error()), map[string]any{"error": err.Error()}
		}
		return fmt.Sprintf("got agent %s", agent.Name), agentResponse(agent)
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
		agents, _ := s.store.ListAgents(ctx, ListOpts{})
		return "got health", map[string]any{"agents": len(agents), "status": "ok"}
	case "propose_agent_create":
		return s.stageProposal(ctx, history, emit, ProposalAgentCreate, args)
	case "propose_agent_update":
		return s.stageProposal(ctx, history, emit, ProposalAgentUpdate, args)
	case "propose_agent_delete":
		return s.stageProposal(ctx, history, emit, ProposalAgentDelete, args)
	case "propose_provider_create":
		return s.stageProposal(ctx, history, emit, ProposalProviderCreate, args)
	case "propose_provider_update":
		return s.stageProposal(ctx, history, emit, ProposalProviderUpdate, args)
	case "propose_provider_delete":
		return s.stageProposal(ctx, history, emit, ProposalProviderDelete, args)
	}
	return "unknown tool " + name, map[string]any{"error": "unknown tool"}
}
