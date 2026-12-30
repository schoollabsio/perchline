// Tests for the "which operators reference this secret" rule, single-sourced in
// lib/secrets.ts and read by both the secrets list and the secret detail page.
import { describe, expect, it } from 'vitest'
import { secretReferencedBy } from './secrets'

describe('secretReferencedBy', () => {
  it('returns the ids of the operators whose permissions.env name the secret', () => {
    const operators = [
      { id: 'alpha', permissions: { env: ['SHARED', 'API_KEY'] } },
      { id: 'beta', permissions: { env: ['API_KEY'] } },
      { id: 'gamma', permissions: { env: ['OTHER'] } },
    ]
    expect(secretReferencedBy(operators, 'API_KEY')).toEqual(['alpha', 'beta'])
  })

  it('leaves an operator out when it declares no env list at all', () => {
    const operators = [{ id: 'alpha', permissions: {} }, { id: 'beta' }, { id: 'gamma' }]
    expect(secretReferencedBy(operators, 'API_KEY')).toEqual([])
  })

  it('matches the name exactly, never by prefix', () => {
    const operators = [{ id: 'alpha', permissions: { env: ['API_KEY'] } }]
    expect(secretReferencedBy(operators, 'API')).toEqual([])
    expect(secretReferencedBy(operators, 'API_KEY_V2')).toEqual([])
  })

  it('returns an empty list for an empty, missing or partial registry', () => {
    expect(secretReferencedBy([], 'API_KEY')).toEqual([])
    expect(secretReferencedBy(null, 'API_KEY')).toEqual([])
    expect(secretReferencedBy(undefined, 'API_KEY')).toEqual([])
  })
})