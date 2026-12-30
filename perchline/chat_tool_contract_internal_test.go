package perchline

// chat_tool_contract_internal_test.go pins the tool contract the model sees:
// the marshaled chatToolDefs() output is snapshotted byte-for-byte, so any
// change to a tool name, description, or parameter schema must be an
// explicit, reviewed change to this snapshot.

import (
	"encoding/json"
	"testing"
)

// chatToolDefsGolden is the exact marshaled tool contract sent to the
// provider: 14 tools, each with its name, description, and parameter schema.
// It is generated from, and pinned to, the table in chat_tool_contract.go.
const chatToolDefsGolden = `[{"type":"function","function":{"name":"list_operators","description":"List operators (id, name, provider, enabled, source). Excludes webhook secrets.","parameters":{"properties":{},"type":"object"}}},{"type":"function","function":{"name":"get_operator","description":"Get one operator by id (metadata).","parameters":{"properties":{"id":{"type":"string"}},"required":["id"],"type":"object"}}},{"type":"function","function":{"name":"list_providers","description":"List shared providers (name, base_url, api, api_key_env, models). Never returns API key values.","parameters":{"properties":{},"type":"object"}}},{"type":"function","function":{"name":"get_provider","description":"Get one provider by name.","parameters":{"properties":{"name":{"type":"string"}},"required":["name"],"type":"object"}}},{"type":"function","function":{"name":"list_secrets","description":"List shared secret metadata (name, has_env, has_manual, updated_at). NEVER returns values.","parameters":{"properties":{},"type":"object"}}},{"type":"function","function":{"name":"list_runs","description":"List recent runs (id, operator_id, trigger, status, started_at).","parameters":{"properties":{"limit":{"type":"integer"}},"type":"object"}}},{"type":"function","function":{"name":"get_run","description":"Get one run by id.","parameters":{"properties":{"id":{"type":"string"}},"required":["id"],"type":"object"}}},{"type":"function","function":{"name":"get_health","description":"Get health (status, operator count).","parameters":{"properties":{},"type":"object"}}},{"type":"function","function":{"name":"propose_operator_create","description":"Stage a proposal to create (or update) an operator. NOT applied until the user clicks Apply in the UI. Operator fields: id (required), name, description, prompt, model, provider, schedule, enabled, max_runtime, max_rounds, delegate_targets (array of ids), permissions, imports, model_opts.","parameters":{"properties":{"description":{"type":"string"},"operator":{"type":"object"}},"required":["operator"],"type":"object"}}},{"type":"function","function":{"name":"propose_operator_update","description":"Stage a proposal to hot-patch an existing operator. NOT applied until the user clicks Apply. Fields: id (required), description, fields (object with any operator fields to set).","parameters":{"properties":{"description":{"type":"string"},"fields":{"type":"object"},"id":{"type":"string"}},"required":["id","fields"],"type":"object"}}},{"type":"function","function":{"name":"propose_operator_delete","description":"Stage a proposal to permanently soft-delete an operator. NOT applied until the user clicks Apply.","parameters":{"properties":{"description":{"type":"string"},"id":{"type":"string"}},"required":["id"],"type":"object"}}},{"type":"function","function":{"name":"propose_provider_create","description":"Stage a proposal to create a shared provider. NOT applied until the user clicks Apply. Provider fields: name (required), base_url, api, auth_header, api_key_env, models (array of {id}).","parameters":{"properties":{"description":{"type":"string"},"provider":{"type":"object"}},"required":["provider"],"type":"object"}}},{"type":"function","function":{"name":"propose_provider_update","description":"Stage a proposal to hot-patch a shared provider. NOT applied until the user clicks Apply.","parameters":{"properties":{"description":{"type":"string"},"fields":{"type":"object"},"name":{"type":"string"}},"required":["name","fields"],"type":"object"}}},{"type":"function","function":{"name":"propose_provider_delete","description":"Stage a proposal to delete a shared provider. Blocked if operators reference it. NOT applied until the user clicks Apply.","parameters":{"properties":{"description":{"type":"string"},"name":{"type":"string"}},"required":["name"],"type":"object"}}}]`

// TestChatToolDefsContractSnapshot pins the marshaled tool contract: the JSON
// the provider sees for all 14 tools. A snapshot mismatch means the contract
// changed, which is only ever an intentional, reviewed change.
func TestChatToolDefsContractSnapshot(t *testing.T) {
	got, err := json.Marshal(chatToolDefs())
	if err != nil {
		t.Fatalf("marshal chat tool defs: %v", err)
	}
	if string(got) != chatToolDefsGolden {
		t.Errorf("tool contract changed\n got: %s\nwant: %s", got, chatToolDefsGolden)
	}
	// The structural check below keeps a future edit that changes the golden
	// from silently dropping or renaming a tool: the table always advertises
	// exactly these 14 names, in this order.
	wantNames := []string{
		"list_operators", "get_operator",
		"list_providers", "get_provider",
		"list_secrets", "list_runs", "get_run", "get_health",
		"propose_operator_create", "propose_operator_update", "propose_operator_delete",
		"propose_provider_create", "propose_provider_update", "propose_provider_delete",
	}
	defs := chatToolDefs()
	if len(defs) != len(wantNames) {
		t.Fatalf("tool defs = %d, want %d", len(defs), len(wantNames))
	}
	for i, want := range wantNames {
		if defs[i].Function.Name != want {
			t.Errorf("tool def %d = %q, want %q", i, defs[i].Function.Name, want)
		}
	}
}
