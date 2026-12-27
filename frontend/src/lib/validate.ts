// Validation rules the forms share, so the client and the server cannot drift.

/**
 * The env-var-name rule, mirroring the server's `validSecretName` in
 * `perchline/secrets.go` — letters, digits and underscores, no leading digit,
 * and at most 128 characters.
 */
const ENV_VAR_NAME = /^[A-Za-z_][A-Za-z0-9_]{0,127}$/

/**
 * The one message for a bad env var name, or null when the name is fine.
 *
 * Callers check "is it empty" themselves, so this only reports a name that is
 * present but malformed.
 */
export function envVarNameError(name: string): string | null {
  if (!ENV_VAR_NAME.test(name))
    return `Invalid env var name "${name}" — letters, digits and underscores only, must not start with a digit, and 128 characters or fewer`
  return null
}