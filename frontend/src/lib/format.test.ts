// Regression tests for the count line's pluralization rule, the one client-side
// rule every count line imports: "3 operators", "1 operator", with the screen's own
// detail appended after a middot.
import { describe, expect, it } from 'vitest'
import { countLabel } from './format'

describe('countLabel', () => {
  it('pluralizes the noun', () => {
    expect(countLabel(0, 'operator')).toBe('0 operators')
    expect(countLabel(1, 'operator')).toBe('1 operator')
    expect(countLabel(2, 'operator')).toBe('2 operators')
  })

  it('appends the screen detail after a middot, and only when there is one', () => {
    expect(countLabel(3, 'secret', '1 from env · 2 manual')).toBe('3 secrets · 1 from env · 2 manual')
    expect(countLabel(3, 'provider')).toBe('3 providers')
  })
})
