package perchline

import (
	"context"
	"regexp"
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

// validSecretName reports whether name is a plausible env-var name
// (e.g. "GITHUB_TOKEN"). Used to reject empty or malformed names.
func validSecretName(name string) bool {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`).MatchString(name)
}

// standardSecretEnvVars are the API-key env vars Perchline passes through to pi
// for the built-in providers, regardless of which operator uses them.
var standardSecretEnvVars = []string{
	"ANTHROPIC_API_KEY",
	"OPENAI_API_KEY",
	"GEMINI_API_KEY",
	"OPENROUTER_API_KEY",
}

// SeedSecrets is a thin delegation to the SecretsManager collaborator, kept
// as the boot-time seeding entry point for the CLI and tests.
func (s *Server) SeedSecrets(ctx context.Context) (int, error) {
	return s.secrets.Seed(ctx)
}
