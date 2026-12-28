// The single source of truth for the provider and API-type catalogs shown in the
// UI. Import from here instead of hardcoding arrays, so the copies cannot drift
// out of sync. The server mirrors this catalog in perchline/providers.go.

// Built-in providers pi understands natively. An operator may reference one by
// name, or infer it from the model string (e.g. "anthropic/claude-…").
export const BUILTIN_PROVIDERS = ['anthropic', 'openai', 'gemini', 'google', 'openrouter']

// The API types pi's models.json accepts for a custom provider. See pi's
// docs/models.md.
export const MODEL_APIS = ['openai-completions', 'openai-responses', 'anthropic-messages', 'google-generative-ai']

// The API type selected by default when creating a custom provider.
export const DEFAULT_MODEL_API = MODEL_APIS[0]
