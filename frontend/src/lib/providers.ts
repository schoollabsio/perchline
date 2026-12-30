// providers.ts is the one client-side definition of the provider and API-type
// catalogs shown in the UI. Import from here instead of hardcoding arrays, so
// the copies cannot drift out of sync.
//
// The server owns the same two lists in perchline/providers.go, and the rules
// that judge a provider entry live here in ./providerEntry.ts, over there in
// perchline/custom_provider.go and perchline/http.go. Both sides are maintained
// by hand and kept in step by testdata/provider-validation-cases.json, which
// the tests on both sides read.

// Built-in providers pi understands natively. An operator may reference one by
// name, or infer it from the model string (e.g. "anthropic/claude-…").
export const BUILTIN_PROVIDERS = ['anthropic', 'openai', 'gemini', 'google', 'openrouter']

// The API types pi's models.json accepts for a custom provider. See pi's
// docs/models.md.
export const MODEL_APIS = ['openai-completions', 'openai-responses', 'anthropic-messages', 'google-generative-ai']

// The API type selected by default when creating a custom provider.
export const DEFAULT_MODEL_API = MODEL_APIS[0]
