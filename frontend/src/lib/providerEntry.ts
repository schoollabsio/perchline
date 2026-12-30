// providerEntry.ts is the one client-side definition of "what makes a provider
// entry acceptable", shared by every screen that lets an operator declare one.
//
// The server enforces the same rules (perchline/custom_provider.go: the entry
// rules, and perchline/http.go: the name rule), so both sides accept exactly the
// same entries. The contract is written down as data in
// testdata/provider-validation-cases.json, which the tests on both sides read:
// change the rule here AND there, never a third copy.
//
// The catalogs the rules judge against live in ./providers.ts, and the env var
// name rule lives in ./envVarName.ts. Nothing here re-declares them.

import { BUILTIN_PROVIDERS, MODEL_APIS } from './providers'
import { envVarNameError } from './envVarName'

/** Longest accepted provider name, in characters. */
export const PROVIDER_NAME_MAX_LENGTH = 64

/**
 * The character rule for a provider name: lowercase letters, digits, dot,
 * underscore or dash. The length cap is PROVIDER_NAME_MAX_LENGTH — a name is
 * acceptable when it fits both halves of the rule.
 */
export const PROVIDER_NAME_PATTERN = /^[a-z0-9._-]+$/

/** One model row as an operator typed it. Every field is raw text, because the
 *  form collects it as text and only the id is part of the rule. */
export interface ProviderEntryModel {
  id: string
  name?: string
  context_window?: string | number
  max_tokens?: string | number
}

/** An entry as an operator typed it: the fields the rules judge, before the
 *  canonicalization the server applies on the way in. */
export interface ProviderEntryDraft {
  name: string
  base_url: string
  api: string
  auth_header?: boolean
  api_key_env: string
  models: ProviderEntryModel[]
}

/** Text with surrounding whitespace removed. A field the user left out is empty,
 *  and empty is what the rules reject. */
function asText(value: string | number | undefined): string {
  return value == null ? '' : String(value).trim()
}

/** Whether an API type names a catalogued API type, compared case-insensitively
 *  after trimming, so "OpenAI-Completions" and "openai-completions" match. */
export function isValidAPIType(api: string): boolean {
  return MODEL_APIS.includes(canonicalAPIType(api))
}

/** The canonical (trimmed, lowercase) form of an API type: the value an entry
 *  stores and the value models.json receives. */
export function canonicalAPIType(api: string): string {
  return asText(api).toLowerCase()
}

/** Whether a name is a built-in provider, matched exactly. The character rule
 *  already admits lowercase only, so no folding happens here: "OpenAI" is not
 *  "openai", it is simply not an allowed name. */
export function isBuiltInProviderName(name: string): boolean {
  return BUILTIN_PROVIDERS.includes(asText(name))
}

/** Whether a name is an acceptable provider name. Surrounding space is ignored. */
export function isValidProviderName(name: string): boolean {
  const trimmed = asText(name)
  return trimmed.length <= PROVIDER_NAME_MAX_LENGTH && PROVIDER_NAME_PATTERN.test(trimmed)
}

/**
 * The one message builder for the name rule: returns what to show for a bad
 * name, or an empty string when the name is acceptable. The character rule runs
 * before the built-in check, so a case-variant of a built-in name is refused as
 * a bad name rather than as a shadowed one.
 */
export function providerNameError(name: string): string {
  const n = asText(name)
  if (!n) return 'Name is required'
  if (n.length > PROVIDER_NAME_MAX_LENGTH) {
    return `Name must be ${PROVIDER_NAME_MAX_LENGTH} characters or fewer`
  }
  if (!PROVIDER_NAME_PATTERN.test(n)) {
    return 'Name must be lowercase letters, digits, dots, dashes or underscores'
  }
  if (isBuiltInProviderName(n)) {
    return `"${n}" is a built-in provider — the registry is for custom providers`
  }
  return ''
}

/**
 * The one message builder for the entry rules: returns what to show for an
 * unacceptable entry, or an empty string when the entry is acceptable. Screens
 * show one message at a time, so each reads the first problem.
 */
export function providerEntryError(entry: ProviderEntryDraft): string {
  return providerEntryProblems(entry)[0] ?? ''
}

/**
 * The one definition of the entry rules, on the client side: every problem with
 * an entry, in the order the rules run. An empty result means the entry is
 * acceptable.
 */
export function providerEntryProblems(entry: ProviderEntryDraft): string[] {
  const problems: string[] = []

  const baseURL = asText(entry.base_url)
  if (!baseURL) {
    problems.push('Base URL is required')
  } else if (!/^https?:\/\//i.test(baseURL)) {
    problems.push('Base URL must start with http:// or https://')
  }

  const api = canonicalAPIType(entry.api)
  if (!api) {
    problems.push('API type is required')
  } else if (!isValidAPIType(api)) {
    problems.push(`Unknown API type "${asText(entry.api)}"`)
  }

  const apiKeyEnv = asText(entry.api_key_env)
  if (!apiKeyEnv) {
    problems.push('API key env var name is required')
  } else {
    const envProblem = envVarNameError('API key env var name', apiKeyEnv)
    if (envProblem) problems.push(envProblem)
  }

  const models = entry.models.filter((m) => !isBlankModel(m))
  if (models.length === 0) {
    problems.push('At least one model is required')
  } else {
    const seen = new Set<string>()
    for (const m of models) {
      const id = asText(m.id)
      if (!id) {
        problems.push('Every model needs an id')
        continue
      }
      // Ids are matched exactly, unlike API types: "a" and "A" are two ids, and
      // a repeated one is refused rather than stored, because a duplicate makes
      // every reference to it ambiguous.
      if (seen.has(id)) {
        problems.push(`Duplicate model id "${id}"`)
        continue
      }
      seen.add(id)
    }
  }

  return problems
}

/** Whether a row the user typed carries anything at all. An unfilled row is not
 *  an error — the user is still typing — so the rules ignore it and let the
 *  "at least one model" rule speak. */
function isBlankModel(m: ProviderEntryModel): boolean {
  return asText(m.id) === '' && asText(m.name) === '' && asText(m.context_window) === '' && asText(m.max_tokens) === ''
}