package perchline

import "testing"

// TestMigrateProposalKinds checks that legacy "agent_*" proposal kinds saved
// in an older chat.json are normalized to the current "operator_*" kinds on
// load, so pre-upgrade pending proposals can still be applied.
func TestMigrateProposalKinds(t *testing.T) {
	h := ChatHistory{
		Messages: []ChatMessage{},
		Proposals: []Proposal{
			{ID: "prop_1", Kind: "agent_create", Status: ProposalStatusPending},
			{ID: "prop_2", Kind: "agent_update", Status: ProposalStatusPending},
			{ID: "prop_3", Kind: "agent_delete", Status: ProposalStatusPending},
			{ID: "prop_4", Kind: ProposalOperatorCreate, Status: ProposalStatusPending},
			{ID: "prop_5", Kind: "provider_create", Status: ProposalStatusPending},
			{ID: "prop_6", Kind: "agent", Status: ProposalStatusPending}, // unknown kind: left as-is
		},
	}

	migrateProposalKinds(&h)

	want := []string{
		"operator_create",
		"operator_update",
		"operator_delete",
		"operator_create",
		"provider_create",
		"agent",
	}
	for i, w := range want {
		if got := h.Proposals[i].Kind; got != w {
			t.Errorf("proposals[%d].Kind = %q, want %q", i, got, w)
		}
	}
}
