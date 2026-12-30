import { describe, expect, it } from 'vitest'
import { countLabel } from './format'

describe('countLabel', () => {
  it('renders the singular form for exactly one', () => {
    expect(countLabel(1, 'target')).toBe('1 target')
  })

  it('renders the plural form for zero-many', () => {
    expect(countLabel(0, 'target')).toBe('none')
    expect(countLabel(3, 'target')).toBe('3 targets')
  })

  it('takes a custom label for the empty case', () => {
    expect(countLabel(0, 'operator', '—')).toBe('—')
  })
})