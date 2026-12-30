package perchline

import (
	"reflect"
	"testing"
)

// TestUniqueSortedEnvVars checks that uniqueSortedEnvVars deduplicates and
// sorts the env var names referenced by a provider catalog.
func TestUniqueSortedEnvVars(t *testing.T) {
	got := uniqueSortedEnvVars(map[string]string{
		"anthropic":  "ANTHROPIC_API_KEY",
		"openai":     "OPENAI_API_KEY",
		"gemini":     "GEMINI_API_KEY",
		"google":     "GEMINI_API_KEY", // duplicate env var: the alias must dedupe
		"openrouter": "OPENROUTER_API_KEY",
		"acme":       "ACME_B_KEY",
	})
	want := []string{"ACME_B_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("uniqueSortedEnvVars() = %v, want %v", got, want)
	}

	if empty := uniqueSortedEnvVars(map[string]string{}); len(empty) != 0 {
		t.Errorf("uniqueSortedEnvVars(empty) = %v, want an empty slice", empty)
	}
}

// TestAPISet checks that apiTypeSet builds a lookup set from the ordered
// API-type list, and that validModelAPIs stays in step with modelAPIs.
func TestAPISet(t *testing.T) {
	set := apiTypeSet([]string{"openai-completions", "anthropic-messages"})
	for _, api := range []string{"openai-completions", "anthropic-messages"} {
		if !set[api] {
			t.Errorf("apiTypeSet() missing %q", api)
		}
	}
	if set["unknown-api"] {
		t.Error(`apiTypeSet() reports unknown-api as valid`)
	}

	// Every listed API type must be a member of the valid set, and vice versa.
	for _, api := range modelAPIs {
		if !validModelAPIs[api] {
			t.Errorf("validModelAPIs is missing %q, but modelAPIs lists it", api)
		}
	}
	for api := range validModelAPIs {
		found := false
		for _, m := range modelAPIs {
			if m == api {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("validModelAPIs contains %q, but modelAPIs does not", api)
		}
	}
}

// TestModelAPIsHint checks that modelAPIsHint renders the accepted API types
// for error messages.
func TestModelAPIsHint(t *testing.T) {
	want := "openai-completions, openai-responses, anthropic-messages, google-generative-ai"
	if got := modelAPIsHint(); got != want {
		t.Errorf("modelAPIsHint() = %q, want %q", got, want)
	}
}

// TestStandardSecretEnvVars checks the env vars Perchline passes through to pi
// for the built-in providers: one per distinct key, sorted.
func TestStandardSecretEnvVars(t *testing.T) {
	want := []string{"ANTHROPIC_API_KEY", "GEMINI_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY"}
	if !reflect.DeepEqual(standardSecretEnvVars, want) {
		t.Errorf("standardSecretEnvVars = %v, want %v", standardSecretEnvVars, want)
	}
}
