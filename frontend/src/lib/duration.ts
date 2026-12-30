// The one client-side definition of "what is a valid duration", shared by every
// form that asks the user for one. It mirrors the server's authoritative rule
// (perchline/agent.go: ValidateSchedule calls time.ParseDuration on the
// interval, then rejects any duration that is not greater than zero), so the
// client and the server accept exactly the same set of durations. Change the
// rule there AND here, never a third copy.
//
// The rule, in Go's words: a duration string is a possibly signed sequence of
// decimal numbers, each with optional fraction and a unit suffix, such as
// "300ms", "-1.5h" or "2h45m". Valid time units are "ns", "us" (or "µs",
// "μs" — Go accepts both micro signs, U+00B5 and U+03BC), "ms", "s", "m",
// "h".
//
// The parser below is a faithful transcription of Go's time.ParseDuration
// (see go/src/time/format.go): the same digit-walk, the same unit table, the
// same overflow rules. Integer parts are accumulated exactly (bigint); the
// fractional contribution is computed in float64, exactly as Go does, because
// JS numbers are the same IEEE 754 doubles. A value is acceptable when it
// parses to a positive number of nanoseconds that fits Go's Duration (at most
// 2^63-1 nanoseconds).

/**
 * The units Go's time package accepts, with their factors in nanoseconds —
 * Go's unitMap, transcribed. Both micro signs are accepted, exactly as in Go:
 * U+00B5 MICRO SIGN and U+03BC GREEK SMALL LETTER MU. A Map is used (not an
 * object literal) so the lookup sees only these keys: an input unit like
 * "toString" must be unknown, not an inherited property.
 */
const UNIT_NANOS: ReadonlyMap<string, bigint> = new Map([
  ['ns', 1n],
  ['us', 1_000n],
  ['\u00B5s', 1_000n], // U+00B5 MICRO SIGN
  ['\u03BCs', 1_000n], // U+03BC GREEK SMALL LETTER MU
  ['ms', 1_000_000n],
  ['s', 1_000_000_000n],
  ['m', 60_000_000_000n],
  ['h', 3_600_000_000_000n],
])

/** 2^63, the boundary Go's parser uses: a group's nanosecond count above it
 *  is an overflow, and the total must fit in a signed int64. */
const MAX_NANOS = 1n << 63n

/** The rule in words, for messages that explain it. */
const DURATION_RULE = 'a decimal number with a unit suffix (ns, us, ms, s, m, h)'

/**
 * Consume the leading [0-9]* of the value and return its exact integer value
 * and the rest, or null when the digit run cannot be represented (Go's
 * leadingInt errors on overflow, and never on an empty run).
 */
function leadingInt(s: string): { value: bigint; rest: string } | null {
  let i = 0
  let value = 0n
  for (; i < s.length; i++) {
    const c = s[i]
    if (c < '0' || c > '9') break
    if (value > MAX_NANOS / 10n) {
      // Go's leadingInt rejects an integer that cannot be represented.
      return null
    }
    value = value * 10n + BigInt(c.charCodeAt(0) - 48)
    if (value > MAX_NANOS) {
      return null
    }
  }
  return { value, rest: s.slice(i) }
}

/**
 * Consume the leading [0-9]* after a decimal point and return the digit
 * integer, its scale (10 raised to the number of digits), and the rest.
 * Transcribed from Go's leadingFraction, which never fails: once the digit
 * run cannot be represented, it freezes and skips further digits rather than
 * erroring, so the fraction keeps the value it had reached.
 */
function leadingFraction(s: string): { value: bigint; scale: bigint; rest: string } {
  let i = 0
  let value = 0n
  let scale = 1n
  let frozen = false
  for (; i < s.length; i++) {
    const c = s[i]
    if (c < '0' || c > '9') break
    if (frozen) continue
    if (value > (MAX_NANOS - 1n) / 10n) {
      // It's possible for overflow to give a positive number, so take care.
      frozen = true
      continue
    }
    const y = value * 10n + BigInt(c.charCodeAt(0) - 48)
    if (y > MAX_NANOS) {
      frozen = true
      continue
    }
    value = y
    scale *= 10n
  }
  return { value, scale, rest: s.slice(i) }
}

/**
 * Parse a duration string exactly the way Go's time.ParseDuration does, and
 * return the total as an exact integer number of nanoseconds, or null when Go
 * would return an error.
 */
function parseDuration(s: string): bigint | null {
  // Consume [-+]?
  let sign = 1
  if (s.length > 0 && (s[0] === '-' || s[0] === '+')) {
    if (s[0] === '-') sign = -1
    s = s.slice(1)
  }
  // Special case: if all that is left is "0", this is zero.
  if (s === '0') return 0n
  if (s === '') return null // Go: invalid duration

  let total = 0n
  // Go's parser loops while there is input: [-+]?([0-9]*(\.[0-9]*)?[a-z]+)+
  // — each group is a number (integer part, optional fraction) followed by a
  // unit, and groups simply follow one another (e.g. "1h30m", "30s30s").
  while (s !== '') {
    // The next character must be [0-9.].
    if (!((s[0] >= '0' && s[0] <= '9') || s[0] === '.')) return null

    // Consume [0-9]*
    const beforeInt = s.length
    const intPart = leadingInt(s)
    if (intPart === null) return null
    s = intPart.rest
    const pre = beforeInt !== s.length // whether we consumed anything before a period

    // Consume (\.[0-9]*)?
    let post = false
    let fracValue = 0n
    let fracScale = 1n
    if (s !== '' && s[0] === '.') {
      s = s.slice(1)
      const beforeFrac = s.length
      const frac = leadingFraction(s)
      fracValue = frac.value
      fracScale = frac.scale
      s = frac.rest
      post = beforeFrac !== s.length // whether we consumed anything after a period
    }
    if (!pre && !post) {
      // no digits (e.g. ".s" or "-.s")
      return null
    }

    // Consume unit.
    let i = 0
    for (; i < s.length; i++) {
      const c = s[i]
      if (c === '.' || (c >= '0' && c <= '9')) break
    }
    if (i === 0) {
      // Go: "missing unit in duration" — a group with no unit.
      return null
    }
    const unit = s.slice(0, i)
    s = s.slice(i)
    const unitNanos = UNIT_NANOS.get(unit)
    if (unitNanos === undefined) {
      // Go: "unknown unit"
      return null
    }
    if (intPart.value > MAX_NANOS / unitNanos) {
      // Go: overflow check on the integer part before it is multiplied.
      return null
    }
    let groupNanos = intPart.value * unitNanos
    if (fracValue > 0n) {
      // Go converts the fraction with float64: f * (unit / scale), truncated.
      // JS numbers are the same IEEE 754 doubles, so the result is identical.
      groupNanos += BigInt(Math.trunc(Number(fracValue) * (Number(unitNanos) / Number(fracScale))))
      if (groupNanos > MAX_NANOS) {
        // Go: overflow check on the group total.
        return null
      }
    }
    total += groupNanos
    if (total > MAX_NANOS) {
      // Go: overflow check on the running total.
      return null
    }
  }
  // Go: a negative duration skips the final range check and is returned as-is;
  // a positive duration must fit in a signed int64 (Duration is int64
  // nanoseconds), so the total may not reach 2^63.
  if (sign < 0) return -total
  if (total > MAX_NANOS - 1n) return null
  return total
}

/**
 * Whether a value is an acceptable duration: it must parse the way Go's
 * time.ParseDuration parses it, and — matching the server's rule — the
 * result must be greater than zero.
 */
export function isValidDuration(value: string): boolean {
  if (!value) return false
  const nanos = parseDuration(value)
  return nanos !== null && nanos > 0n
}

/**
 * The one message builder for the rule: returns what to show for a bad value,
 * or an empty string when the value is acceptable. `field` names the input
 * the value came from ("Interval"), so every form words the same rule the
 * same way.
 */
export function durationError(field: string, value: string): string {
  if (!value) return ''
  const nanos = parseDuration(value)
  if (nanos === null) {
    return `${field} "${value}" is not a valid duration (${DURATION_RULE})`
  }
  if (nanos <= 0n) {
    return `${field} "${value}" must be greater than zero`
  }
  return ''
}