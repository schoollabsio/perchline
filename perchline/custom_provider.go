package perchline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// CustomModel is one model definition inside a CustomProvider. It is compiled
// into pi's models.json at launch. Uses snake_case for config consistency with
// the rest of the Operator; Perchline serializes it to camelCase when writing the file.
type CustomModel struct {
	ID            string `json:"id" yaml:"id"`
	Name          string `json:"name,omitempty" yaml:"name,omitempty"`
	Reasoning     bool   `json:"reasoning,omitempty" yaml:"reasoning,omitempty"`
	ContextWindow int    `json:"context_window,omitempty" yaml:"context_window,omitempty"`
	MaxTokens     int    `json:"max_tokens,omitempty" yaml:"max_tokens,omitempty"`
}

// CustomProvider is the pi custom-provider definition for a provider pi does
// not know natively (the API type, endpoint, auth, and model catalog). The api
// key is carried as the NAME of an environment variable whose value lives in
// Perchline's own environment: Perchline passes the value to pi at launch and never
// persists it — the generated models.json references it as "$<NAME>".
//
// Custom providers live in the shared registry (keyed by name); operators
// reference one by name via their provider field.
type CustomProvider struct {
	BaseURL    string        `json:"base_url" yaml:"base_url"`
	API        string        `json:"api" yaml:"api"`
	AuthHeader bool          `json:"auth_header,omitempty" yaml:"auth_header,omitempty"`
	APIKeyEnv  string        `json:"api_key_env" yaml:"api_key_env"`
	Models     []CustomModel `json:"models" yaml:"models"`
}

// piModel is the camelCase shape pi's models.json expects for one model.
type piModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	Reasoning     bool   `json:"reasoning,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	MaxTokens     int    `json:"maxTokens,omitempty"`
}

// piProvider is the camelCase shape pi's models.json expects for one provider.
type piProvider struct {
	BaseURL    string    `json:"baseUrl"`
	API        string    `json:"api"`
	AuthHeader bool      `json:"authHeader,omitempty"`
	APIKey     string    `json:"apiKey,omitempty"`
	Models     []piModel `json:"models"`
}

// piProvidersFile is the top-level shape of pi's models.json.
type piProvidersFile struct {
	Providers map[string]piProvider `json:"providers"`
}

// ModelsJSON renders the models.json pi reads for one registry provider. It
// carries no secrets: the apiKey is emitted as the "$<ENV_VAR>" reference pi
// resolves from its own environment at request time. Returns nil when the
// provider resolves to nothing custom (empty or a built-in name).
func ModelsJSON(registry map[string]CustomProvider, providerName string) ([]byte, error) {
	if providerName == "" {
		return nil, nil
	}
	p, ok := registry[providerName]
	if !ok {
		return nil, fmt.Errorf("provider %s is not in the registry", providerName)
	}
	models := make([]piModel, 0, len(p.Models))
	for _, m := range p.Models {
		models = append(models, piModel{
			ID:            m.ID,
			Name:          m.Name,
			Reasoning:     m.Reasoning,
			ContextWindow: m.ContextWindow,
			MaxTokens:     m.MaxTokens,
		})
	}
	file := piProvidersFile{
		Providers: map[string]piProvider{
			providerName: {
				BaseURL:    p.BaseURL,
				API:        p.API,
				AuthHeader: p.AuthHeader,
				// Never emit the key value — reference it by env-var name.
				APIKey: "$" + p.APIKeyEnv,
				Models: models,
			},
		},
	}
	return json.Marshal(file)
}

// resolveProviderForOperator is the single place provider resolution is defined
// for validation and launch: explicit provider wins, otherwise the provider is
// inferred from the model string (first path segment).
func resolveProviderForOperator(provider, model string) string {
	if p := strings.TrimSpace(provider); p != "" {
		return p
	}
	m := strings.TrimSpace(model)
	if i := strings.IndexByte(m, '/'); i > 0 {
		return m[:i]
	}
	return m
}

// resolveCustomProvider is the single place an operator's provider is resolved
// for launch: explicit provider wins, otherwise the provider is inferred from
// the model string (first path segment). Returns "" when nothing custom is
// involved (empty/built-in name).
func resolveCustomProvider(a *Operator) string {
	if a == nil {
		return ""
	}
	provider := resolveProviderForOperator(a.Provider, a.Model)
	if provider == "" {
		return ""
	}
	if _, builtin := ProviderEnvVar(provider); builtin {
		return ""
	}
	return provider
}

// ProviderEntryProblems validates one registry entry (shape + the optional
// model check). Pass model == "" to skip the model-membership check (e.g.
// when creating/editing a provider without an operator in mind).
//
// This is the server-side owner of the entry rules: the name rule lives in
// validProviderName, and the client owns its own copy in
// frontend/src/lib/providerEntry.ts. The two are kept in step by
// testdata/provider-validation-cases.json, which both sides read, so a rule
// that changes here without the same change there fails the suite.
func ProviderEntryProblems(provider string, p CustomProvider, model string) []string {
	var problems []string

	baseURL := strings.TrimSpace(p.BaseURL)
	lowerURL := strings.ToLower(baseURL)
	if baseURL == "" {
		problems = append(problems, fmt.Sprintf("provider %s: base_url is required", provider))
	} else if !strings.HasPrefix(lowerURL, "http://") && !strings.HasPrefix(lowerURL, "https://") {
		problems = append(problems, fmt.Sprintf("provider %s: base_url must start with http:// or https://", provider))
	}

	api := strings.TrimSpace(p.API)
	if api == "" {
		problems = append(problems, fmt.Sprintf("provider %s: api is required (%s)", provider, modelAPIsHint()))
	} else if !validModelAPIs[strings.ToLower(api)] {
		problems = append(problems, fmt.Sprintf("provider %s: unknown api %q (expected %s)", provider, p.API, modelAPIsHint()))
	}

	apiKeyEnv := strings.TrimSpace(p.APIKeyEnv)
	switch {
	case apiKeyEnv == "":
		problems = append(problems, fmt.Sprintf("provider %s: api_key_env is required (the env var name holding the api key, e.g. \"RADIANCE_API_KEY\")", provider))
	case !validSecretName(apiKeyEnv):
		// The same rule the secrets routes enforce: a key env var is an env var
		// name, so the registry rejects the malformed and over-length ones here
		// rather than at launch.
		problems = append(problems, fmt.Sprintf("provider %s: %s", provider, envVarNameError("api_key_env", apiKeyEnv)))
	}

	if len(p.Models) == 0 {
		problems = append(problems, fmt.Sprintf("provider %s: models must not be empty", provider))
	} else {
		// Ids are matched exactly, unlike API types: "a" and "A" are two model ids.
		// A repeated id is rejected rather than stored, because a duplicate makes
		// every reference to it ambiguous — models.json would carry the same id
		// twice and pi could not tell which entry an operator meant.
		seen := map[string]bool{}
		reported := map[string]bool{}
		for _, m := range p.Models {
			id := strings.TrimSpace(m.ID)
			if id == "" {
				problems = append(problems, fmt.Sprintf("provider %s: every model entry needs a non-empty id", provider))
				continue
			}
			if seen[id] {
				if !reported[id] {
					reported[id] = true
					problems = append(problems, fmt.Sprintf("provider %s: duplicate model id %q", provider, id))
				}
				continue
			}
			seen[id] = true
		}
		if model := strings.TrimSpace(model); model != "" && !seen[model] {
			problems = append(problems, fmt.Sprintf("provider %s: model %q is not in its models list", provider, model))
		}
	}
	return problems
}

// ProviderProblems returns human-readable problems with the custom provider
// layer for an operator. Only the operator's resolved provider is checked — the
// registry could carry many providers in use by other operators.
func ProviderProblems(registry map[string]CustomProvider, provider, model string) []string {
	provider = resolveProviderForOperator(provider, model)
	if provider == "" {
		return nil
	}
	if _, builtin := ProviderEnvVar(provider); builtin {
		return nil
	}
	p, ok := registry[provider]
	if !ok {
		return []string{fmt.Sprintf("provider %s is not a known built-in and has no entry in the providers registry", provider)}
	}
	return ProviderEntryProblems(provider, p, model)
}

// CustomProviderEnv renders "<NAME>=<value>" entries for the api-key env var
// of ONE registry provider. The key value is resolved from the shared secret
// store (environment-seeded or a manual override) and never persisted in files —
// pi receives it at launch, where models.json resolves it from the same variable.
// When the store is nil (the container runner, which receives secrets via the
// container environment) the value falls back to the process environment.
// The store parameter is typed as the narrow SecretStore: only ResolveSecret
// is needed, and any Store (or SecretStore) satisfies it.
func CustomProviderEnv(ctx context.Context, store SecretStore, registry map[string]CustomProvider, providerName string) []string {
	if providerName == "" {
		return nil
	}
	p, ok := registry[providerName]
	if !ok {
		return nil
	}
	name := strings.TrimSpace(p.APIKeyEnv)
	if name == "" {
		return nil
	}
	if v, ok := resolveSecretValue(ctx, store, name); ok && v != "" {
		return []string{name + "=" + v}
	}
	return nil
}

// resolveSecretValue is the one place Perchline reads a secret by name: the store
// when present, the process environment otherwise. Secrets are never read
// from anywhere else.
func resolveSecretValue(ctx context.Context, store SecretStore, name string) (string, bool) {
	if store != nil {
		return store.ResolveSecret(ctx, name)
	}
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v, true
	}
	return "", false
}

// providersForOperator returns a minimal providers snapshot for one operator: just
// the registry entry (if any) it resolves to. Used to build the RunSpec for a
// container launch, which must not carry the whole registry.
func providersForOperator(a *Operator, registry map[string]CustomProvider) map[string]CustomProvider {
	provider := resolveCustomProvider(a)
	if provider == "" {
		return nil
	}
	p, ok := registry[provider]
	if !ok {
		return nil
	}
	return map[string]CustomProvider{provider: p}
}
