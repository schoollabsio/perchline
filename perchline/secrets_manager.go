package perchline

import (
	"context"
	"os"
	"sort"
	"strings"
)

// secretsManagerStore is the slice of the persistence surface the secrets
// policy reads and writes. It names the six methods this file calls, spanning
// the provider, operator, and secret domains, and deliberately omits the whole
// run domain: a change to ListRuns, AppendEvent, or any other run method
// cannot reach this type. A Store satisfies it, as does any narrower type
// declaring the same six methods.
type secretsManagerStore interface {
	// ListOperators returns the stored operators, so their declared
	// Permissions.Env can be treated as a managed secret name.
	ListOperators(ctx context.Context, opts ListOpts) ([]*Operator, error)
	// ListProviders returns the shared provider registry, so its api-key env
	// vars can be treated as managed secret names.
	ListProviders(ctx context.Context) (map[string]CustomProvider, error)
	// ListSecrets returns metadata for every stored name, ordered by name.
	// An empty registry yields an empty list, never an error.
	ListSecrets(ctx context.Context) ([]SecretMeta, error)
	// SetSecret upserts the manual value for a name.
	SetSecret(ctx context.Context, name, value string) error
	// DeleteSecret clears the manual override; an unknown name is not an error.
	DeleteSecret(ctx context.Context, name string) error
	// SeedSecret inserts the environment-seeded value only when the name is
	// not yet stored.
	SeedSecret(ctx context.Context, name, value string) error
}

// SecretsManager owns the secrets policy: the set of names Perchline manages,
// boot seeding from the environment, and presence metadata. It holds a
// reference to only the persistence methods the policy uses (never the Server),
// so the policy is testable on its own. Values are one-way: no method here
// returns a secret value — only metadata (SecretMeta).
type SecretsManager struct {
	store secretsManagerStore
}

// NewSecretsManager returns a SecretsManager over the given store. The store is
// typed as secretsManagerStore, so only the methods this file calls are
// reachable.
func NewSecretsManager(store secretsManagerStore) *SecretsManager {
	return &SecretsManager{store: store}
}

// names returns the union of every secret name Perchline manages:
// the api_key_env of every shared provider, every operator's declared
// Permissions.Env, the API-key env var of every built-in provider in use,
// and the standard provider keys.
func (m *SecretsManager) names(ctx context.Context) ([]string, error) {
	names := make(map[string]bool)

	providers, err := m.store.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if name := strings.TrimSpace(p.APIKeyEnv); name != "" {
			names[name] = true
		}
	}

	operators, err := m.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return nil, err
	}
	for _, a := range operators {
		for _, name := range a.Permissions.Env {
			if name = strings.TrimSpace(name); name != "" {
				names[name] = true
			}
		}
		if name, ok := providerEnv(a); ok && name != "" {
			names[name] = true
		}
	}

	// The four standard built-in provider keys are always manageable, even
	// if no operator currently uses them.
	for _, name := range standardSecretEnvVars {
		names[name] = true
	}

	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// List returns the effective metadata for every known secret name — provider
// keys, operators' declared Permissions.Env, and the standard built-in keys —
// with values excluded, unioned with the stored names: a stored-but-
// unreferenced secret is still managed, so it must appear (and be deletable)
// here.
func (m *SecretsManager) List(ctx context.Context) ([]SecretMeta, error) {
	known, err := m.names(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := m.store.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]SecretMeta, len(stored))
	for _, meta := range stored {
		byName[meta.Name] = meta
	}
	union := map[string]bool{}
	for _, n := range known {
		union[n] = true
	}
	for _, meta := range stored {
		union[meta.Name] = true
	}
	sorted := make([]string, 0, len(union))
	for n := range union {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	out := make([]SecretMeta, 0, len(sorted))
	for _, name := range sorted {
		if meta, ok := byName[name]; ok {
			out = append(out, meta)
			continue
		}
		out = append(out, SecretMeta{Name: name}) // known but unset
	}
	return out, nil
}

// Set stores (or overwrites) the manual override for one name. The raw value
// is written through to the store and is never read back by this method.
func (m *SecretsManager) Set(ctx context.Context, name, value string) error {
	return m.store.SetSecret(ctx, name, value)
}

// Delete clears the manual override for one name. The environment-seeded
// value (if any) stays — the name still resolves to it — and the row is
// deleted only when nothing else remains.
func (m *SecretsManager) Delete(ctx context.Context, name string) error {
	return m.store.DeleteSecret(ctx, name)
}

// Meta reads a name's current metadata back from the store. An error yields an
// unset-looking view rather than failing the caller — a secret row that
// disappears mid-request should not crash the API.
func (m *SecretsManager) Meta(ctx context.Context, name string) SecretMeta {
	stored, err := m.store.ListSecrets(ctx)
	if err != nil {
		return SecretMeta{Name: name}
	}
	for _, meta := range stored {
		if meta.Name == name {
			return meta
		}
	}
	return SecretMeta{Name: name}
}

// Seed reads Perchline's own environment once at boot and inserts every
// known secret name that has no row yet. Names with an existing row are
// skipped — stored values (manual or previously seeded) win over the env.
// Returns the number of names seeded.
func (m *SecretsManager) Seed(ctx context.Context) (int, error) {
	names, err := m.names(ctx)
	if err != nil {
		return 0, err
	}
	states, err := m.store.ListSecrets(ctx)
	if err != nil {
		return 0, err
	}
	have := make(map[string]bool, len(states))
	for _, meta := range states {
		have[meta.Name] = true
	}
	seeds := 0
	for _, name := range names {
		if have[name] {
			continue
		}
		v := strings.TrimSpace(os.Getenv(name))
		if v == "" {
			continue // nothing to seed — the name shows as "unset" in the UI
		}
		if err := m.store.SeedSecret(ctx, name, v); err != nil {
			return seeds, err
		}
		seeds++
	}
	return seeds, nil
}
