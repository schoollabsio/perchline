package perchline

// The tool contract the model sees, and the tool-result envelope every tool
// response is written in. This module owns both: the names, descriptions, and
// parameter schemas of the chat tools (one table, one source of truth for what
// is advertised to the provider), and the failure envelope the tool layer
// reports through (one constructor, one place the shape is written).

// chatToolDef is one advertised tool in the outbound completion request.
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

// toolErrorEnvelope is the tool-result failure envelope: {"error": <message>}.
// This named type is the single owner of the failure shape; every failure path
// in chat_tools.go and chat_mutate.go builds the envelope through toolFailure
// below, so the shape is written exactly once and never re-decided per tool.
type toolErrorEnvelope struct {
	Error string `json:"error"`
}

// toolFailure builds a tool-result failure: the message shown to the model
// (each call site keeps its own wording, unchanged) plus the shared error
// envelope. This is the only place the failure envelope is constructed.
func toolFailure(message, detail string) (string, any) {
	return message, toolErrorEnvelope{Error: detail}
}
