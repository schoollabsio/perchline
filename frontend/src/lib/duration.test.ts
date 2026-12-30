// Tests for the shared duration rule: the client must accept exactly what the
// server accepts (Go's time.ParseDuration, plus the server's greater-than-zero
// requirement), so these tests pin the rule down input by input.
import { describe, expect, it } from 'vitest'
import { durationError, isValidDuration } from './duration'

describe('isValidDuration', () => {
  // The cases from the issue's divergence table, re-verified against the
  // server: these are the inputs the two copies used to disagree on.
  it('accepts what the server accepts', () => {
    for (const value of ['30s', '5m', '1h', '1.5h', '90m30.5s', '2h45m', '300ms', '+30s', '+.5h', '.5s', '5.s', '3.0s', '0.1s', '1h30m', '30s30s', '1h30m0.5s', '3m5s', '5m30s', '30s30s30s', '30µs', '30μs', '5ms', '3m', '1ns']) {
      expect(isValidDuration(value), value).toBe(true)
    }
  })

  it('rejects what the server rejects', () => {
    for (const value of ['1d', '0s', '-3m', '30S', '30 M', '30 secs', '30s ', ' 30s', '0.0', '00', '0.0s', '30s.5', '.s', '-.s', '', ' ', '-', '+', '3', '3.', '5.5.5s', '+3.3.3', '30s30.5', '1.5.5h', 'ns', 'us', 's', 'm', 'h', '30d', '30w', '30y', '30S30S', '30 s', 's30', '30.5s.5', '-0s', '+0s', '0.5.5s.5s']) {
      expect(isValidDuration(value), value).toBe(false)
    }
  })

  it('treats zero, in any spelling, as not greater than zero', () => {
    // The server's rule: time.ParseDuration succeeds, but the duration is not
    // greater than zero, so the interval is rejected.
    for (const value of ['0s', '0', '+0', '-0', '0.0s', '0.000s', '0ns', '0m', '0h', '0.0', '00', '0.5.5s.5s']) {
      expect(isValidDuration(value), value).toBe(false)
    }
  })

  it('accepts both micro characters in the us unit', () => {
    // U+00B5 MICRO SIGN and U+03BC GREEK SMALL LETTER MU are distinct
    // characters; Go's unitMap accepts both, and so must this rule.
    expect('\u00B5'.codePointAt(0)).toBe(0x00b5) // MICRO SIGN
    expect('\u03BC'.codePointAt(0)).toBe(0x03bc) // GREEK SMALL LETTER MU
    expect(isValidDuration('30\u00B5s')).toBe(true)
    expect(isValidDuration('30\u03BCs')).toBe(true)
    expect(isValidDuration('30\u00B5S')).toBe(false) // case still matters
    expect(isValidDuration('30\u00B5')).toBe(false) // no trailing s
  })

  it('rejects values that cannot fit Go\'s Duration', () => {
    // Go's parser rejects a duration whose nanosecond count exceeds 2^63-1.
    expect(isValidDuration('9223372036854775807ns')).toBe(true) // 2^63-1 ns
    expect(isValidDuration('9223372036854775808ns')).toBe(false) // 2^63 ns
    expect(isValidDuration('256204744073709551615ns')).toBe(false) // more digits than 2^63-1
    expect(isValidDuration('2562047h')).toBe(true) // 2562047h is just under 2^63 ns
    expect(isValidDuration('2562048h')).toBe(false) // 2562048h is just over
    expect(isValidDuration('9223372036854775807h')).toBe(false) // the integer part alone overflows
    expect(isValidDuration('9223372036854775808h')).toBe(false)
  })

  it('rejects units that are not Go units, including names inherited from Object.prototype', () => {
    // The unit table is a Map, so an input unit like "toString" is unknown
    // rather than an inherited property; Go's map lookup behaves the same.
    for (const value of ['0.valueOf', '0.toString', '0.constructor', '5isFinite', '3undefined', '1NaN', '2JSON', '0.0hasOwnProperty', '7length', '9propertyIsEnumerable']) {
      expect(isValidDuration(value), value).toBe(false)
    }
  })

  it('does not trim or normalize: the rule applies to the exact string', () => {
    // Go's parser has no whitespace tolerance; neither does this rule.
    expect(isValidDuration('30s ')).toBe(false)
    expect(isValidDuration(' 30s')).toBe(false)
    expect(isValidDuration('3 0s')).toBe(false)
    expect(isValidDuration('30s\n')).toBe(false)
  })

  it('mirrors the fractional-digit freeze: digits past the precision cap are ignored, not rejected', () => {
    // Go's leadingFraction freezes once the digit run cannot be represented
    // and skips further digits, so extra fractional digits never change the
    // accept/reject result beyond the cap.
    expect(isValidDuration('0.99999999999999999999s')).toBe(true) // 20 nines: freezes, still > 0
    expect(isValidDuration('0.00000000000000000001s')).toBe(false) // 20 digits: the 1 is frozen away, total is 0
    expect(isValidDuration('1.00000000000000000001s')).toBe(true) // the frozen tail does not sink the total
  })
})

describe('durationError', () => {
  it('returns an empty string for an acceptable value', () => {
    expect(durationError('Interval', '30s')).toBe('')
    expect(durationError('Interval', '5m')).toBe('')
    expect(durationError('Interval', '1h')).toBe('')
  })

  it('returns an empty string for an empty value, deferring "required" to the caller', () => {
    // Same behavior as envVarNameError: an empty value is the caller's
    // "required" message, not a rule violation.
    expect(durationError('Interval', '')).toBe('')
  })

  it('names the field and the value for a value that is not a duration', () => {
    expect(durationError('Interval', '1d')).toBe('Interval "1d" is not a valid duration (a decimal number with a unit suffix (ns, us, ms, s, m, h))')
    expect(durationError('Interval', '30S')).toContain('30S')
    expect(durationError('Interval', '30 M')).toContain('30 M')
    expect(durationError('Interval', '30 secs')).toContain('30 secs')
    expect(durationError('Interval', '30s ')).toContain('30s ')
    expect(durationError('Interval', '.s')).toContain('.s')
    expect(durationError('Interval', '-')).toContain('-')
  })

  it('says "must be greater than zero" for a value that parses to zero', () => {
    expect(durationError('Interval', '0s')).toBe('Interval "0s" must be greater than zero')
    expect(durationError('Interval', '0')).toBe('Interval "0" must be greater than zero')
    expect(durationError('Interval', '+0')).toBe('Interval "+0" must be greater than zero')
    expect(durationError('Interval', '-0')).toBe('Interval "-0" must be greater than zero')
    expect(durationError('Interval', '0.0s')).toBe('Interval "0.0s" must be greater than zero')
  })

  it('mentions the unit rule in the message', () => {
    const message = durationError('Interval', '1d')
    expect(message).toContain('ns, us, ms, s, m, h')
  })
})