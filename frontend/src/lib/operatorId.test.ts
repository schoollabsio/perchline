// The one contract for "what is a valid operator id", pinned on the client
// side: the accepted and rejected sets must match the server rule
// (perchline/operator_id.go) case for case, so the two sides cannot drift.
import { describe, expect, it } from 'vitest'
import { OPERATOR_ID_MAX_LENGTH, isOperatorId, operatorIdError } from './operatorId'

// The rule counts characters, not UTF-16 code units: build ids with code
// points so a non-ASCII id is measured the same way on both sides.
const codepoints = (ch: string, n: number): string => ch.repeat(n)

describe('operator id rule', () => {
  it('is capped at 64 characters', () => {
    expect(OPERATOR_ID_MAX_LENGTH).toBe(64)
  })

  const cases: Array<{ name: string; id: string; want: boolean }> = [
    { name: 'simple', id: 'a', want: true },
    { name: 'case is not restricted', id: 'UPPER_ID', want: true },
    { name: 'slash', id: 'a/b', want: false },
    { name: 'backslash', id: 'a\\b', want: false },
    { name: 'only a slash', id: '/', want: false },
    { name: 'dot dot', id: '..', want: false },
    { name: 'dot', id: '.', want: false },
    { name: 'traversal', id: '../etc/evil', want: false },
    { name: 'deep traversal', id: '../../../etc/passwd', want: false },
    { name: 'dotted segments elsewhere are fine', id: 'my.operator', want: true },
    { name: 'double dot inside is fine', id: 'a..b', want: true },
    { name: 'at the cap', id: codepoints('a', OPERATOR_ID_MAX_LENGTH), want: true },
    { name: 'one over the cap', id: codepoints('a', OPERATOR_ID_MAX_LENGTH + 1), want: false },
    { name: 'non-ASCII counted in characters', id: codepoints('á', 45), want: true },
    { name: 'empty', id: '', want: false },
    { name: 'spaces only', id: '   ', want: false },
  ]

  for (const tc of cases) {
    it(`accepts or rejects ${tc.name}`, () => {
      expect(isOperatorId(tc.id)).toBe(tc.want)
      // The rule ignores surrounding whitespace: the same verdict applies to
      // the same id with padding, and the message builder answers '' for an
      // acceptable value.
      expect(isOperatorId(`  ${tc.id}  `)).toBe(tc.want)
    })
  }

  it('rejects rather than normalizes', () => {
    // A bad value gets a message; the rule never rewrites the value.
    expect(operatorIdError('a/b')).toContain('a/b')
    expect(operatorIdError('a/b')).toContain('must not contain')
    expect(operatorIdError('..')).not.toBe('')
    expect(operatorIdError(codepoints('a', 65))).toContain('64')
  })

  it('words the message the same way for every bad value', () => {
    const message = operatorIdError('a\\b')
    expect(message.startsWith('Operator id "a\\b" is not valid (')).toBe(true)
    expect(message).toContain(`at most ${OPERATOR_ID_MAX_LENGTH} characters`)
  })

  it('returns an empty message for an acceptable or empty value', () => {
    // The "required" guard stays in the form: the message builder is not the
    // missing-field check.
    expect(operatorIdError('a')).toBe('')
    expect(operatorIdError('  a  ')).toBe('')
    expect(operatorIdError('')).toBe('')
    expect(operatorIdError('   ')).toBe('')
  })
})