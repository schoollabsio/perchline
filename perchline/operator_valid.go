package perchline

// operator_valid.go is the single owner of the operator-definition rule:
// "which operator definitions are valid".
//
// The rule is written here exactly once. Every entry point that accepts an
// operator definition — the API create/update paths, the proposal staging
// path, the YAML loader, and the CLI validator — asks the helpers here, so
// the copies cannot drift: the same definition gets the same accept/reject
// answer on every surface, because the answer comes from the same function
// call.
//
// The rule: an operator definition must declare a non-empty name, a
// non-empty prompt, at least one declared permission (default-deny grants
// nothing), valid env var names, and a `max_runtime` that time.ParseDuration
// accepts. An empty `max_runtime` means "unset", and the shared default
// policy below supplies the timeout, on every surface.

import (
	"fmt"
	"strings"
	"time"
)

// DefaultMaxRuntime is the one default policy for an operator that declares no
// max_runtime: every surface (the YAML loader and the API create/update
// paths) resolves an empty value to this same duration, so the same missing
// field means the same timeout everywhere.
const DefaultMaxRuntime = "3m"

// effectiveMaxRuntime is the single owner of the max_runtime default policy:
// the per-operator value when set, then the config defaults section on the
// YAML surface (the API surface has no defaults section), then the shared
// default. The result is never empty, so a run always has a timeout.
func effectiveMaxRuntime(own, configDefault string) string {
	if own != "" {
		return own
	}
	if configDefault != "" {
		return configDefault
	}
	return DefaultMaxRuntime
}

// OperatorDefProblems is the single owner of the operator-definition rule: it
// reports the problems with one operator definition, one entry per problem,
// in a stable order. Every entry point — the CLI validator, the API
// create/update paths, and the proposal staging path — asks this one function,
// so the surfaces can never disagree.
func OperatorDefProblems(a *Operator) []string {
	if a == nil {
		return []string{"operator definition is required"}
	}
	var problems []string
	if a.Name == "" {
		problems = append(problems, "missing name")
	}
	if a.Prompt == "" {
		problems = append(problems, "missing prompt")
	}
	if len(a.Permissions.Net) == 0 && len(a.Permissions.Read) == 0 &&
		len(a.Permissions.Write) == 0 && len(a.Permissions.Env) == 0 {
		problems = append(problems, "no permissions declared (default-deny grants nothing)")
	}
	// An operator may only declare env var names the rule accepts — the same
	// rule the secrets routes and the provider registry enforce.
	if err := validateEnvVarNames("permissions.env", a.Permissions.Env); err != nil {
		problems = append(problems, err.Error())
	}
	if a.MaxRuntime != "" {
		if _, err := time.ParseDuration(a.MaxRuntime); err != nil {
			problems = append(problems, "invalid max_runtime "+a.MaxRuntime)
		}
	}
	return problems
}

// ValidateOperatorDef is the exported entry point of the single owner: it
// reports the first problem with an operator definition, or nil when the
// definition is valid. Callers that map problems to HTTP status codes use
// the returned *ValidationError as their signal.
func ValidateOperatorDef(a *Operator) error {
	if problems := OperatorDefProblems(a); len(problems) > 0 {
		return &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	return nil
}

// operatorTimeout resolves the run timeout an operator definition declares.
// An empty value means "unset" and resolves to the shared default, so the
// same missing field means the same timeout on every surface. An unparseable
// value is an error the run reports, never a silent skip: a typo like "99x"
// fails the run instead of starting it with no timeout.
func operatorTimeout(a *Operator) (time.Duration, error) {
	rt := a.MaxRuntime
	if rt == "" {
		rt = DefaultMaxRuntime
	}
	d, err := time.ParseDuration(rt)
	if err != nil {
		return 0, fmt.Errorf("invalid max_runtime %q: %w", rt, err)
	}
	return d, nil
}
