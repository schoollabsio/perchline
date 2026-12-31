package perchline

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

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

// The rules these tests pin down: the per-kind proposal validation has one owner.
// Both the staging path (validateProposal) and the apply path (executeProposal)
// run the mutation helpers' prepare steps, so a body one rejects the other rejects
// with the same message, and the normalization the helpers do is visible on the
// operator both paths agree on.

// probePaths runs one proposal body down both paths and returns the error each
// reports: the staging path (validateProposal) and the apply path
// (executeProposal), the two entry points every proposal passes through.
func probePaths(t *testing.T, srv *Server, kind, target string, body map[string]any) (stage, apply error) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	p := Proposal{ID: "prop-parity", Kind: kind, Target: target, Body: raw}
	stage = srv.validateProposal(context.Background(), &p)
	_, apply = srv.executeProposal(context.Background(), p)
	return stage, apply
}

// TestProposalStagingAndApplyShareOneRuleSet is the regression test for the
// duplicated-validation finding. A body the helpers reject at apply time must be
// rejected at staging time too, with the same message and the same error type —
// the two paths used to run separate copies of the rules, and the copies had
// already diverged.
func TestProposalStagingAndApplyShareOneRuleSet(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   string
		target string
		body   map[string]any
		want   string
	}{
		{
			name:   "operator create: a malformed env var name",
			kind:   ProposalOperatorCreate,
			target: "parity-op",
			body: map[string]any{
				"id":          "parity-op",
				"name":        "Parity",
				"prompt":      "do work",
				"provider":    "openai",
				"model":       "gpt-test",
				"permissions": map[string]any{"env": []string{"bad name"}},
			},
			want: `permissions.env "bad name" is not a valid env var name`,
		},
		{
			name:   "operator update: a malformed env var name",
			kind:   ProposalOperatorUpdate,
			target: "daily-digest",
			body: map[string]any{
				"permissions": map[string]any{"env": []string{"9bad"}},
			},
			want: `permissions.env "9bad" is not a valid env var name`,
		},
		{
			name:   "operator create: a model the operator's provider does not serve",
			kind:   ProposalOperatorCreate,
			target: "parity-op",
			body: map[string]any{
				"id": "parity-op", "prompt": "do work", "provider": "acme", "model": "acme/other",
			},
			want: `provider acme: model "acme/other" is not in its models list`,
		},
		{
			name:   "provider create: an invalid name",
			kind:   ProposalProviderCreate,
			target: "Bad Name",
			body: map[string]any{
				"name": "Bad Name", "base_url": "https://beta.example/v1", "api": "openai-completions",
				"api_key_env": "BETA_API_KEY", "models": []map[string]any{{"id": "gpt-test", "name": "GPT Test"}},
			},
			want: "provider name may contain only lowercase letters, digits, '.', '_' and '-'",
		},
		{
			name:   "provider update: an entry the rules reject",
			kind:   ProposalProviderUpdate,
			target: "openai",
			body:   map[string]any{"api_key_env": "no key"},
			want:   `api_key_env "no key" is not a valid env var name`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newScheduleProbe(t)

			stage, apply := probePaths(t, srv, tc.kind, tc.target, tc.body)
			if stage == nil {
				t.Fatalf("staging accepted a body the rules reject (%s)", tc.want)
			}
			if !strings.Contains(stage.Error(), tc.want) {
				t.Errorf("staging error = %q, want it to contain %q", stage.Error(), tc.want)
			}
			if apply == nil {
				t.Fatalf("apply accepted a body staging rejected")
			}
			if !strings.Contains(apply.Error(), tc.want) {
				t.Errorf("apply error = %q, want it to contain %q", apply.Error(), tc.want)
			}
			// Both paths answer with the same typed failure, so the approve route maps
			// the same message to the same status code either way.
			for _, err := range []error{stage, apply} {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Errorf("error %v is %T, want *ValidationError", err, err)
				}
			}
		})
	}
}

// TestProposalStagingNormalizesWhatTheApplyPathStores checks the other half of
// parity: the steps the staging copy used to miss — pruning an empty schedule and
// trimming the declared env var names — now run on both paths, and what the store
// ends up holding is the entry both paths validated.
func TestProposalStagingNormalizesWhatTheApplyPathStores(t *testing.T) {
	srv, _ := newScheduleProbe(t)

	p := Proposal{
		ID:     "prop-parity",
		Kind:   ProposalOperatorCreate,
		Target: "parity-op",
		Body: json.RawMessage(`{
			"id": "  parity-op  ",
			"name": "Parity",
			"prompt": "do work",
			"provider": "openai",
			"model": "gpt-test",
			"permissions": {"env": ["  PARITY_KEY  "]},
			"schedule": {"cron": "", "interval": ""}
		}`),
	}
	if err := srv.validateProposal(context.Background(), &p); err != nil {
		t.Fatalf("staging rejected a valid operator: %v", err)
	}
	if _, err := srv.executeProposal(context.Background(), p); err != nil {
		t.Fatalf("apply rejected the operator staging accepted: %v", err)
	}

	stored, err := srv.store.GetOperator(context.Background(), "parity-op")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Schedule != nil {
		t.Errorf("stored operator kept an empty schedule: %+v", *stored.Schedule)
	}
	if got := stored.Permissions.Env; len(got) != 1 || got[0] != "PARITY_KEY" {
		t.Errorf("stored env names = %q, want [PARITY_KEY]", got)
	}
}
