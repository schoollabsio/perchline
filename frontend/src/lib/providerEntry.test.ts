// The provider rules are written once per language and pinned to one shared
// contract: testdata/provider-validation-cases.json. This file feeds every case
// in that table through the client-side rules and asserts the client gives the
// answer the table says. The server-side copy (perchline/custom_provider.go and
// perchline/http.go) is held to the same table by
// perchline/provider_entry_contract_test.go, so a rule that changes here without
// the same change there fails the suite on one side.
//
// The table is the contract, not a fixture: a case the client disagrees with is a
// bug in the client.
import { describe, expect, it } from 'vitest'

import { BUILTIN_PROVIDERS, MODEL_APIS } from './providers'
import {
  canonicalAPIType,
  isBuiltInProviderName,
  isValidAPIType,
  isValidProviderName,
  providerEntryError,
  providerEntryProblems,
  providerNameError,
} from './providerEntry'
import sharedTable from '../../../testdata/provider-validation-cases.json'

interface TableCase {
  id: string
  expect: 'accept' | 'reject'
  rule: string
  entry: {
    name: string
    base_url: string
    api: string
    api_key_env: string
    models: { id: string; name?: string; context_window?: number; max_tokens?: number }[]
  }
}

interface Table {
  description: string
  catalog: { providers: string[]; apiTypes: string[] }
  cases: TableCase[]
}

/** Whether the client accepts the case: the name rule and the entry rules must
 *  both pass, which is what the create form requires before it submits. */
function accepts(c: TableCase): boolean {
  if (providerNameError(c.entry.name)) return false
  return providerEntryProblems(c.entry).length === 0
}

/** The one shared table, imported from the repository root: the same file the Go
 *  tests read, so neither side can drift from it unnoticed. */
const table = sharedTable as Table

describe('the shared table', () => {
  it('lists cases on both sides, so a one-sided change cannot pass silently', () => {
    const accepted = table.cases.filter((c) => c.expect === 'accept')
    const rejected = table.cases.filter((c) => c.expect === 'reject')
    expect(accepted.length, 'accepted cases').toBeGreaterThan(0)
    expect(rejected.length, 'rejected cases').toBeGreaterThan(0)
  })

  it('names a rule for every case, so a disagreement is traceable', () => {
    for (const c of table.cases) {
      expect(c.rule, `case ${c.id}`).toBeTruthy()
    }
  })
})

describe('provider entry rules match the shared table', () => {
  it.each(table.cases.map((c) => [c.id, c] as const))('holds %s to the answer the table gives', (_id, c) => {
    expect(accepts(c), `case ${c.id} (${c.rule})`).toBe(c.expect === 'accept')
  })

  it('reports a problem for every case it rejects', () => {
    for (const c of table.cases.filter((c) => c.expect === 'reject')) {
      const named = providerNameError(c.entry.name) ? 1 : 0
      expect(providerEntryProblems(c.entry).length + named, `case ${c.id}`).toBeGreaterThan(0)
    }
  })
})

describe('name rule', () => {
  it('rejects an empty name', () => {
    expect(providerNameError('')).toBe('Name is required')
    expect(providerNameError('   ')).toBe('Name is required')
  })

  it('caps the length at 64 characters', () => {
    expect(providerNameError('a'.repeat(64))).toBe('')
    expect(providerNameError('a'.repeat(65))).toBe('Name must be 64 characters or fewer')
  })

  it('allows every character the rule names', () => {
    for (const name of ['acme', 'acme-large', 'acme_large', 'acme.large', 'acme123']) {
      expect(providerNameError(name), name).toBe('')
    }
  })

  it('rejects every character the rule does not name', () => {
    for (const name of ['Acme', 'MY KEY', 'acme/large', 'acme:large', 'acme@large']) {
      expect(providerNameError(name), name).toBeTruthy()
    }
  })

  it('folds surrounding space before it judges, and nothing else', () => {
    expect(providerNameError('  acme  ')).toBe('')
    expect(providerNameError('Acme')).toBeTruthy()
  })

  it('refuses a built-in name, in any casing', () => {
    for (const name of [...BUILTIN_PROVIDERS, 'OPENAI', 'Anthropic']) {
      expect(providerNameError(name), name).toBeTruthy()
    }
    expect(providerNameError('openai')).toBe('"openai" is a built-in provider — the registry is for custom providers')
  })
})

describe('API type rule', () => {
  it('matches the catalog case-insensitively, so a variant is accepted', () => {
    expect(canonicalAPIType('OpenAI-Completions')).toBe('openai-completions')
    expect(canonicalAPIType('  openai-responses ')).toBe('openai-responses')
  })

  it('stores the canonical lowercase form, which is what models.json receives', () => {
    const entry = { ...table.cases[0].entry, api: 'OpenAI-Completions' }
    expect(providerEntryProblems(entry)).toEqual([])
    expect(canonicalAPIType(entry.api)).toBe('openai-completions')
  })

  it('rejects a type outside the catalog, whatever its casing', () => {
    expect(providerEntryProblems({ ...table.cases[0].entry, api: 'openai-chat' })).toContain(
      'Unknown API type "openai-chat"',
    )
    expect(providerEntryProblems({ ...table.cases[0].entry, api: 'OpenAI-Chat' })).toContain(
      'Unknown API type "OpenAI-Chat"',
    )
  })

  it('rejects an empty type', () => {
    expect(providerEntryProblems({ ...table.cases[0].entry, api: '' })).toContain('API type is required')
  })
})

describe('model list rule', () => {
  const base = table.cases[0].entry

  it('rejects an empty list', () => {
    expect(providerEntryProblems({ ...base, models: [] })).toContain('At least one model is required')
  })

  it('rejects a row with no id', () => {
    expect(providerEntryProblems({ ...base, models: [{ id: '', name: 'Blank' }] })).toContain(
      'Every model needs an id',
    )
  })

  it('rejects a repeated id, and names it', () => {
    const problems = providerEntryProblems({
      ...base,
      models: [
        { id: 'dup' },
        { id: 'dup' },
      ],
    })
    expect(problems).toContain('Duplicate model id "dup"')
  })

  it('trims before it compares, so two ids that differ only in space are one', () => {
    const problems = providerEntryProblems({
      ...base,
      models: [
        { id: '  dup  ' },
        { id: 'dup' },
      ],
    })
    expect(problems).toContain('Duplicate model id "dup"')
  })

  it('accepts ids that differ only in case, which are two ids', () => {
    expect(
      providerEntryProblems({
        ...base,
        models: [
          { id: 'radiance-large' },
          { id: 'Radiance-large' },
        ],
      }),
    ).toEqual([])
  })
})

describe('the shared catalog', () => {
  it('lists the same provider names the table declares', () => {
    expect(BUILTIN_PROVIDERS).toEqual(table.catalog.providers)
  })

  it('lists the same API types the table declares', () => {
    expect(MODEL_APIS).toEqual(table.catalog.apiTypes)
  })
})

describe('the predicate helpers', () => {
  it('judge a name by the same rule the message builder states', () => {
    for (const name of ['acme', 'acme.large', 'acme_large', 'acme-large', 'acme123']) {
      expect(isValidProviderName(name), name).toBe(true)
    }
    for (const name of ['', '   ', 'Acme', 'acme/large', 'a'.repeat(65)]) {
      expect(isValidProviderName(name), name).toBe(false)
    }
  })

  it('fold surrounding space on a name, and nothing else', () => {
    expect(isValidProviderName('  acme  ')).toBe(true)
    expect(isValidProviderName('Acme')).toBe(false)
  })

  it('match an API type case-insensitively after trimming', () => {
    for (const api of ['openai-completions', 'OpenAI-Completions', '  anthropic-messages  ']) {
      expect(isValidAPIType(api), api).toBe(true)
    }
    for (const api of ['', 'openai-chat', 'OpenAI-Chat']) {
      expect(isValidAPIType(api), api).toBe(false)
    }
  })

  it('match a built-in name exactly, without folding case', () => {
    for (const name of BUILTIN_PROVIDERS) {
      expect(isBuiltInProviderName(name), name).toBe(true)
    }
    for (const name of ['OpenAI', 'ANTHROPIC', 'Gemini', 'Google', 'OpenRouter', 'acme', '']) {
      expect(isBuiltInProviderName(name), name).toBe(false)
    }
  })
})

describe('the message builders', () => {
  const base = table.cases[0].entry

  it('report the first problem with an entry, and nothing when it is acceptable', () => {
    expect(providerEntryError(base)).toBe('')
    expect(providerEntryError({ ...base, base_url: '' })).toBe('Base URL is required')
    expect(providerEntryError({ ...base, models: [] })).toBe('At least one model is required')
  })

  it('report the name rule before the entry rules, which is the order the form runs them in', () => {
    const entry = { ...base, name: 'Anthropic' }
    expect(providerNameError(entry.name)).toBe('Name must be lowercase letters, digits, dots, dashes or underscores')
  })

  it('report a duplicate id by naming it', () => {
    const entry = {
      ...base,
      models: [
        { id: 'dup' },
        { id: 'dup' },
      ],
    }
    expect(providerEntryProblems(entry)).toContain('Duplicate model id "dup"')
  })
})
