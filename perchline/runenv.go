package perchline

import (
	"context"
	"strings"
)

// runenv.go is the single owner of the "which environment variables an operator
// run receives" rule. Both execution modes — the in-process executor and the
// container launcher — assemble their launch env through resolveRunEnv here, so
// the two paths cannot drift.
//
// The policy is least-privilege, matching the container rule this file replaces:
//
//   - only the standard provider key the operator declares is passed (the env var
//     implied by its explicit Provider field, or by the provider segment of its
//     model string) — not every key present in the shared store;
//   - custom-provider API keys resolve through CustomProviderEnv;
//   - Permissions.Env stays default-deny: only the vars listed there pass
//     through;
//   - the delegate variables (PERCHLINE_BASE_URL / PERCHLINE_DELEGATE_TARGETS)
//     appear only for an operator that has delegate targets and a non-empty
//     server base URL.
//
// Every value is read through resolveSecretValue, the one place Perchline reads
// a secret by name, so the process-environment fallback applies on every path.

// resolveRunEnv returns the ["KEY=value"] entries every launch path hands pi:
// the operator's provider key, the custom-provider API key, the operator's
// allowed env vars, and the delegate variables. The result is fully resolved:
// callers append whatever the launch mode adds of its own (e.g. the in-process
// executor's Deno flags and agent dir) after this.
func resolveRunEnv(ctx context.Context, store SecretStore, a *Operator, registry map[string]CustomProvider, baseURL string) []string {
	var env []string
	// The provider API key (least-privilege: only the one the operator declares,
	// resolved from the shared store — the environment-seeded value or a manual
	// override).
	if name, ok := providerEnv(a); ok {
		if v, ok := resolveSecretValue(ctx, store, name); ok && v != "" {
			env = append(env, name+"="+v)
		}
	}
	// Custom-provider api keys (resolved from the shared store). These carry no
	// other secrets; models.json references them as "$<NAME>".
	env = append(env, CustomProviderEnv(ctx, store, registry, resolveCustomProvider(a))...)
	// The operator's allowed env vars (default-deny: only vars listed in
	// Permissions.Env pass through).
	for _, name := range a.Permissions.Env {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if v, ok := resolveSecretValue(ctx, store, name); ok && v != "" {
			env = append(env, name+"="+v)
		}
	}
	// Delegate operators get the server base URL + whitelist so the delegate
	// extension can call /v2/operators/{id}/delegate. Operators without delegate
	// targets get nothing, and an empty base URL keeps the extension inert.
	if len(a.DelegateTargets) > 0 && strings.TrimSpace(baseURL) != "" {
		env = append(env, "PERCHLINE_BASE_URL="+baseURL)
		env = append(env, "PERCHLINE_DELEGATE_TARGETS="+strings.Join(a.DelegateTargets, ","))
	}
	return env
}