package perchline

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// SecretMeta describes a secret WITHOUT its value. Values are never returned
// by any API route — once set, the only way to change a manual secret is a
// new set or a delete (which falls back to the environment default).
type SecretMeta struct {
	Name      string    `json:"name"`
	HasEnv    bool      `json:"has_env"`    // an environment value is present (seeded at boot)
	HasManual bool      `json:"has_manual"` // a manually-entered value is present (overrides env)
	UpdatedAt time.Time `json:"updated_at"` // last time the row was touched
}

// envVarNamePattern is the character rule of the one definition of "what is a
// valid env var name": a letter or underscore first, then letters, digits or
// underscores. envVarNameMax is the other half — the length cap — and
// validSecretName below is the one place the two are put together.
var envVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envVarNameMax is the length cap on an env var name, counted in characters.
// The client-side copy (frontend/src/lib/envVarName.ts) enforces the same cap,
// so both sides accept exactly the same set of names.
const envVarNameMax = 127

// envVarNameRule is the one prose description of the rule, so every route that
// rejects a name says the same thing. It is built from envVarNameMax, so the
// number quoted in the message can never drift from the cap the rule enforces.
var envVarNameRule = fmt.Sprintf(
	"letters, digits and underscores only, and must be at most %d characters",
	envVarNameMax,
)

// validSecretName is the authoritative rule: it reports whether name is a
// plausible env-var name (e.g. "GITHUB_TOKEN") — right characters, right length.
// Surrounding whitespace is ignored, so a stored or declared name compares the
// same way on every path that accepts one (secrets routes, provider registry,
// operator permissions).
func validSecretName(name string) bool {
	n := strings.TrimSpace(name)
	return len(n) <= envVarNameMax && envVarNamePattern.MatchString(n)
}

// envVarNameError words the rule for one rejected name, phrased for the input it
// came from ("secret name", "api_key_env", "permissions.env").
func envVarNameError(field, name string) string {
	return fmt.Sprintf("%s %q is not a valid env var name (%s)", field, name, envVarNameRule)
}

// validateEnvVarNames enforces the rule on a declared list of names and reports
// the first entry it rejects. An absent or empty list is fine: operators are
// allowed to declare no env vars at all. An empty entry is not an absent
// declaration, though — it is not a valid env var name — so an entry that is
// empty or whitespace-only is rejected here, on every route that declares a
// list.
func validateEnvVarNames(field string, names []string) error {
	for _, raw := range names {
		n := strings.TrimSpace(raw)
		if n == "" {
			return errors.New(envVarNameError(field, raw))
		}
		if !validSecretName(n) {
			return errors.New(envVarNameError(field, n))
		}
	}
	return nil
}

// normalizeEnvVarNames trims surrounding whitespace from each declared name and
// returns the cleaned list, so the names an operator or provider stores are
// byte-identical to the names the rule validated ("  MY_KEY  " declares
// "MY_KEY"). Callers validate first, so no entry is empty here.
func normalizeEnvVarNames(names []string) []string {
	if names == nil {
		return nil
	}
	out := make([]string, len(names))
	for i, raw := range names {
		out[i] = strings.TrimSpace(raw)
	}
	return out
}

// SeedSecrets is a thin delegation to the SecretsManager collaborator, kept
// as the boot-time seeding entry point for the CLI and tests.
func (s *Server) SeedSecrets(ctx context.Context) (int, error) {
	return s.secrets.Seed(ctx)
}
