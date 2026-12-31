// The one client-side definition of "what is a valid operator id", shared by
// every form that asks the user for one. An id becomes a directory name under
// the agents/ tree on the server, so the rule refuses anything that could
// introduce a new path segment or escape the tree.
//
// The server enforces the same rule (perchline/operator_id.go: the character
// rule and the length cap are defined once there), so both sides accept
// exactly the same set of ids. Change the rule here AND there, never a third
// copy.
//
// The rule counts characters, not UTF-16 code units: use [...value].length,
// not value.length, so a non-ASCII id is measured the same way on both sides.

/** Longest accepted id, in characters. */
export const OPERATOR_ID_MAX_LENGTH = 64

/**
 * The rule in words, for messages that explain it. An id is acceptable when it
 * is non-empty after trimming, contains no `/` or `\`, is neither `.` nor `..`,
 * and fits within OPERATOR_ID_MAX_LENGTH.
 */
const OPERATOR_ID_RULE = `must not contain / or \\, must not be . or .., and must be at most ${OPERATOR_ID_MAX_LENGTH} characters`

/**
 * Whether a value is an acceptable operator id. Surrounding space is ignored,
 * matching the server rule. The rule rejects; it never normalizes.
 */
export function isOperatorId(value: string): boolean {
  const id = value.trim()
  if (!id || id === '.' || id === '..') return false
  if (id.includes('/') || id.includes('\\')) return false
  return [...id].length <= OPERATOR_ID_MAX_LENGTH
}

/**
 * The one message builder for the rule: returns what to show for a bad value, or
 * an empty string when the value is acceptable. The operator id has one input,
 * so unlike envVarName.ts this takes no field parameter. The "required" check
 * stays in the form: this is the rule's message, not the missing-field guard.
 */
export function operatorIdError(value: string): string {
  const id = value.trim()
  if (!id) return ''
  if (!isOperatorId(id)) {
    return `Operator id "${id}" is not valid (${OPERATOR_ID_RULE})`
  }
  return ''
}