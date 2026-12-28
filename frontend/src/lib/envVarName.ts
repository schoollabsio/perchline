// The one client-side definition of "what is a valid env var name", shared by
// every form that asks the user for one (secret name, provider api_key_env,
// operator permissions.env).
//
// The server enforces the same rule (perchline/secrets.go: the pattern and the
// length cap are defined once there), so both sides accept exactly the same set
// of names. Change the rule here AND there, never a third copy.

/** Longest accepted name, in characters. */
export const ENV_VAR_NAME_MAX_LENGTH = 127

/**
 * The character rule: a letter or underscore first, then letters, digits or
 * underscores. The length cap is ENV_VAR_NAME_MAX_LENGTH — a name is acceptable
 * when it fits both halves.
 */
export const ENV_VAR_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/

/** The rule in words, for messages that explain it. */
const ENV_VAR_NAME_RULE = `letters, digits and underscores only, and must be at most ${ENV_VAR_NAME_MAX_LENGTH} characters`

/**
 * Whether a value is an acceptable env var name. Surrounding space is ignored.
 */
export function isValidEnvVarName(value: string): boolean {
  const name = value.trim()
  return name.length <= ENV_VAR_NAME_MAX_LENGTH && ENV_VAR_NAME_PATTERN.test(name)
}

/**
 * The one message builder for the rule: returns what to show for a bad value, or
 * an empty string when the value is acceptable. `field` names the input the
 * value came from ("Secret name", "API key env var name", "Env var name"), so
 * every form words the same rule the same way.
 */
export function envVarNameError(field: string, value: string): string {
  const name = value.trim()
  if (!name) return ''
  if (name.length > ENV_VAR_NAME_MAX_LENGTH) {
    return `${field} must be ${ENV_VAR_NAME_MAX_LENGTH} characters or fewer`
  }
  if (!ENV_VAR_NAME_PATTERN.test(name)) {
    return `${field} "${name}" is not a valid env var name (${ENV_VAR_NAME_RULE})`
  }
  return ''
}