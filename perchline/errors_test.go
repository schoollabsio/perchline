package perchline_test

import (
	"encoding/json"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
)

func TestAPIErrorOperatorIDContract(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		id           string
		wantOperator bool
	}{
		{name: "operator", err: perchline.ErrOperatorNotFound, id: "digest", wantOperator: true},
		{name: "provider", err: perchline.ErrProviderNotFound, id: "custom", wantOperator: false},
		{name: "provider_in_use_sentinel", err: perchline.ErrProviderInUse, id: "custom", wantOperator: false},
		{name: "provider_in_use_concrete", err: &perchline.ProviderInUseError{Name: "custom", Referencing: []string{"digest"}}, id: "custom", wantOperator: false},
		{name: "run", err: perchline.ErrRunNotFound, id: "run-1", wantOperator: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(perchline.NewAPIError(tt.err, 404, tt.id))
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
			_, hasOperatorID := payload["operator_id"]
			if hasOperatorID != tt.wantOperator {
				t.Fatalf("operator_id presence = %v, want %v; body = %s", hasOperatorID, tt.wantOperator, body)
			}
			if _, ok := payload["agent_id"]; ok {
				t.Fatalf("legacy agent_id emitted: %s", body)
			}
		})
	}
}
