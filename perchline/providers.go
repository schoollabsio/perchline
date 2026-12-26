package perchline

import (
	"sort"
	"strings"
)

// providers.go is the single source of truth for the provider catalog and the
// API types a custom provider may declare. Every consumer — env-var resolution,
// secret management, and models.json generation — derives from the definitions
// here, so the lists cannot drift out of sync. The frontend mirrors this catalog
// in frontend/src/lib/providers.ts; the two sides are maintained by hand and
// must be kept in step.

// builtInProviders is the canonical provider catalog: each entry maps a provider
// name (as written on an operator's provider field, or before the slash in a
// model string, e.g. "anthropic") to the environment variable pi reads for that
// provider's API key. "google" is an alias for "gemini".
var builtInProviders = map[string]string{
	"anthropic":  "ANTHROPIC_API_KEY",
	"openai":     "OPENAI_API_KEY",
	"gemini":     "GEMINI_API_KEY",
	"google":     "GEMINI_API_KEY",
	"openrouter": "OPENROUTER_API_KEY",
}

// modelAPIs lists the API types pi's models.json accepts for a custom provider,
// in the order the UI presents them. See pi's docs/models.md.
var modelAPIs = []string{
	"openai-completions",
	"openai-responses",
	"anthropic-messages",
	"google-generative-ai",
}

// ProviderEnvVar maps a provider name to the environment variable pi reads for
// its API key. Perchline uses it to supply only the key an operator declares
// (least privilege); the runner relies on Perchline having passed that variable
// in. The ok result is false for names that are not built-in providers.
func ProviderEnvVar(provider string) (string, bool) {
	env, ok := builtInProviders[normalizeProviderName(provider)]
	return env, ok
}

// normalizeProviderName canonicalizes a provider name for catalog lookups.
func normalizeProviderName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// standardSecretEnvVars are the API-key env vars Perchline passes through to pi
// for the built-in providers, regardless of which operator uses them. Derived
// from the provider catalog above so the two cannot drift.
var standardSecretEnvVars = uniqueSortedEnvVars(builtInProviders)

// uniqueSortedEnvVars returns the distinct env var names referenced by a
// provider catalog, sorted for stable output.
func uniqueSortedEnvVars(providers map[string]string) []string {
	seen := make(map[string]bool, len(providers))
	out := make([]string, 0, len(providers))
	for _, env := range providers {
		if seen[env] {
			continue
		}
		seen[env] = true
		out = append(out, env)
	}
	sort.Strings(out)
	return out
}

// validModelAPIs is the set of API types pi accepts, derived from the modelAPIs
// catalog so the two cannot drift.
var validModelAPIs = apiTypeSet(modelAPIs)

// apiTypeSet builds a lookup set from an ordered API-type list.
func apiTypeSet(apis []string) map[string]bool {
	set := make(map[string]bool, len(apis))
	for _, a := range apis {
		set[a] = true
	}
	return set
}

// modelAPIsHint renders the accepted API types for error messages, e.g.
// "openai-completions, openai-responses, anthropic-messages, google-generative-ai".
func modelAPIsHint() string {
	return strings.Join(modelAPIs, ", ")
}
