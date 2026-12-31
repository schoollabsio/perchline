package perchline

import (
	"context"
	"strings"
)

// resolveRunEnv is the single owner of the rule "which environment variables an
// operator run receives". Both execution modes — in-process (executor.spawnPi)
// and container (Server.runInContainer) — build the run's env through this one
// function, so the two paths cannot drift. The entries are, in order:
//
//  1. the operator's Permissions.Env variables (default-deny: only listed
//     names are passed), resolved from the shared secret store;
//  2. the API key the operator's declared provider needs — least privilege:
//     only the one key implied by the operator's provider/model, never every
//     known provider key;
//  3. the api key env vars of the operator's custom provider (if any), via
//     CustomProviderEnv;
//  4. the delegate variables (PERCHLINE_BASE_URL / PERCHLINE_DELEGATE_TARGETS),
//     only when the operator has delegate targets and a server base URL is set.
//
// The returned slice holds "KEY=value" entries ready to hand to the process
// spawner (in-process) or to docker -e (container).
func resolveRunEnv(ctx context.Context, store SecretStore, baseURL string, a *Operator, registry map[string]CustomProvider) []string {
	var env []string
	// Permissions.Env: default-deny, resolved from the shared store.
	for _, name := range a.Permissions.Env {
		if v, ok := resolveSecretValue(ctx, store, name); ok && v != "" {
			env = append(env, name+"="+v)
		}
	}
	// The provider's api key: only the one var the operator's declared
	// provider implies (least privilege), read through the single secret
	// reader so the environment fallback applies.
	if name, ok := providerEnv(a); ok {
		if v, ok := resolveSecretValue(ctx, store, name); ok && v != "" {
			env = append(env, name+"="+v)
		}
	}
	// Custom-provider api keys (resolved from the shared store). These carry no
	// other secrets; models.json references them as "$<NAME>".
	env = append(env, CustomProviderEnv(ctx, store, registry, resolveCustomProvider(a))...)
	// Delegate operators get the server base URL + whitelist so the delegate
	// extension can call /v2/operators/{id}/delegate.
	if len(a.DelegateTargets) > 0 && baseURL != "" {
		env = append(env, "PERCHLINE_BASE_URL="+baseURL)
		env = append(env, "PERCHLINE_DELEGATE_TARGETS="+strings.Join(a.DelegateTargets, ","))
	}
	return env
}
