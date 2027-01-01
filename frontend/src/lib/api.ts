// Typed fetch wrapper for Perchline's /v2 JSON API.
//
// One request core (`request` below) owns the whole contract: the headers, the
// JSON serialization, the "non-OK response → ApiError" translation and the
// empty-body cases. Every endpoint declared here — and lib/chat.ts — goes
// through it, so a change to error handling happens in one place. The shared API
// token is attached here too, for the same reason: one place owns the credential.

import { getAPIToken } from './apitoken'

export interface OperatorView {
  id: string
  name: string
  description?: string
  prompt?: string
  model?: string
  provider?: string
  enabled?: boolean
  max_runtime?: string
  max_rounds?: number
  schedule?: { cron?: string; interval?: string; input?: string } | null
  permissions?: { net?: string[]; read?: string[]; write?: string[]; env?: string[] }
  model_opts?: { temperature?: number; max_tokens?: number; system?: string }
  imports?: Record<string, string>
  delegate_targets?: string[]
  source?: string
  created_at?: string
  updated_at?: string
  running?: number
  last_run?: { id: string; status: string; started_at?: string } | null
  // webhook_secret deliberately absent — server redaction, never read nor written here.
}

export interface Run {
  id: string
  operator_id: string
  trigger: string
  input?: string
  status: string
  output?: string
  error?: string
  tokens_in: number
  tokens_out: number
  cost_usd: number
  started_at: string | null
  ended_at?: string | null
  duration_ms?: number | null
}

export interface RunEvent {
  id: number
  run_id: string
  seq: number
  type: string
  data: string
  created_at?: string
}

export interface Health {
  status: string
  operators: number
  api_version: string
  running: number
  execution?: string
}

export interface ProviderModel {
  id: string
  name?: string
  reasoning?: boolean
  context_window?: number
  max_tokens?: number
}

export interface Provider {
  name: string
  base_url: string
  api: string
  auth_header?: boolean
  api_key_env: string
  models: ProviderModel[]
  in_use_by?: string[]
}

// Secret metadata — never the value. Values are stored server-side and
// never returned by any route.
export interface Secret {
  name: string
  has_env: boolean
  has_manual: boolean
  updated_at: string
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
  body?: unknown
  accept?: string
  signal?: AbortSignal
}

/**
 * The message a 401 carries when the response has none of its own. A rejected
 * credential has to read differently from a bad request, so the operator can tell
 * the two apart without opening the response body.
 */
const UNAUTHENTICATED =
  'the API rejected the request: the API token is missing or incorrect. Set it with PERCHLINE_API_TOKEN, the --api-token flag, or the token file in the data dir.'

/**
 * Translate a failed response into an ApiError: the server's own
 * `{ error: { message } }` envelope when the body carries one, the bare status
 * otherwise. A 401 always carries the clear message above, whether or not the
 * server said anything, so an authentication failure never reads as a bare
 * "HTTP 401".
 */
async function errorFrom(res: Response): Promise<ApiError> {
  let serverMessage = ''
  try {
    const b = await res.json()
    if (b?.error?.message) serverMessage = b.error.message
  } catch {
    // unreadable body — fall back to the status
  }
  if (res.status === 401) {
    // The server's own wording is kept when it has one, prefixed so the cause is
    // unmistakable; otherwise the message explains what to do about it.
    const detail = serverMessage || 'no valid API token configured'
    return new ApiError(401, `${UNAUTHENTICATED} (${detail})`)
  }
  if (serverMessage) return new ApiError(res.status, serverMessage)
  return new ApiError(res.status, `HTTP ${res.status}`)
}

/**
 * The single request core. It sends the request with the /v2 headers, turns a
 * non-OK response into an ApiError, and hands the response to `decode`, which is
 * where a caller's own response shape lives: a JSON document for every endpoint
 * declared below, an SSE stream for the chat panel (see lib/chat.ts).
 */
export async function request<T>(
  path: string,
  opts: RequestOptions,
  decode: (res: Response) => Promise<T>,
): Promise<T> {
  const headers: Record<string, string> = { Accept: opts.accept ?? 'application/json' }
  // The one credential the API accepts. A request with no token configured on the
  // client goes out unauthenticated and comes back a 401 with a clear message.
  const token = getAPIToken()
  if (token) headers['Authorization'] = `Bearer ${token}`
  const init: RequestInit = { method: opts.method ?? 'GET', headers, signal: opts.signal }
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(opts.body)
  }
  const res = await fetch(path, init)
  if (!res.ok) throw await errorFrom(res)
  return decode(res)
}

/** Read a JSON document out of the response body. */
async function jsonBody<T>(res: Response): Promise<T> {
  return res.json() as Promise<T>
}

// The two delete helpers differ only in what they do with the (empty) response
// body a 204 leaves behind.

/** DELETE that reads nothing back. */
async function del(path: string): Promise<void> {
  await request<null>(path, { method: 'DELETE' }, async () => null)
}

/** DELETE that decodes the response document, when there is one. */
async function delJson<T>(path: string): Promise<T | null> {
  return request<T | null>(path, { method: 'DELETE' }, async (res) =>
    res.status === 204 ? null : jsonBody<T>(res),
  )
}

export const api = {
  health: () => request<Health>('/v2/health', {}, jsonBody),
  operators: () => request<OperatorView[]>('/v2/operators', {}, jsonBody),
  operator: (id: string) => request<OperatorView>(`/v2/operators/${encodeURIComponent(id)}`, {}, jsonBody),
  // Paginate the runs list: newest first. `before` is an RFC 3339 (or date-only)
  // cutoff — only runs started strictly before it are returned.
  runs: (opts: { limit?: number; before?: string } = {}) => {
    const params = new URLSearchParams()
    if (opts.limit !== undefined) params.set('limit', String(opts.limit))
    if (opts.before) params.set('before', opts.before)
    const qs = params.toString()
    return request<Run[]>(`/v2/runs${qs ? `?${qs}` : ''}`, {}, jsonBody)
  },
  run: (id: string) => request<Run>(`/v2/runs/${encodeURIComponent(id)}`, {}, jsonBody),
  events: (id: string) => request<RunEvent[]>(`/v2/runs/${encodeURIComponent(id)}/events`, {}, jsonBody),
  // Invoke an operator from the UI (trigger "http"); returns the reserved run id.
  invoke: (operatorId: string, input: string) =>
    request<{ run_id: string }>(`/v2/operators/${encodeURIComponent(operatorId)}/invoke`, { method: 'POST', body: { input } }, jsonBody),
  // Stop a pending or running run (POST /v2/runs/{id}/stop). Returns the updated run.
  stop: (id: string) => request<Run>(`/v2/runs/${encodeURIComponent(id)}/stop`, { method: 'POST', body: {} }, jsonBody),
  // Hot-patch update (PUT /v2/operators/{id}). Presence-based merge: any field present
  // in the body overwrites the stored value; absent fields are preserved.
  // Schedule is special: an object sets it, null or an empty object clears it.
  // The server owns id/source and re-stamps updated_at + re-arms schedules.
  update: (id: string, body: unknown) =>
    request<OperatorView>(`/v2/operators/${encodeURIComponent(id)}`, { method: 'PUT', body }, jsonBody),
  // Create or update an operator by id (POST /v2/operators). The server owns id/source
  // and re-arms schedules. 201 when the id is new; 200 when it already exists.
  create: (body: unknown) => request<OperatorView>('/v2/operators', { method: 'POST', body }, jsonBody),
  // Soft-delete an operator (DELETE /v2/operators/{id}): the record and its runs
  // survive in the store, but the operator is hidden from the UI and the API. 204.
  delete: (id: string) => del(`/v2/operators/${encodeURIComponent(id)}`),
  // Shared custom-provider registry (/v2/providers). The list endpoint wraps the array.
  providers: () => request<{ providers: Provider[] }>('/v2/providers', {}, jsonBody).then((r) => r.providers),
  provider: (name: string) => request<Provider>(`/v2/providers/${encodeURIComponent(name)}`, {}, jsonBody),
  createProvider: (body: { name: string; base_url: string; api: string; auth_header?: boolean; api_key_env: string; models: ProviderModel[] }) =>
    request<Provider>('/v2/providers', { method: 'POST', body }, jsonBody),
  updateProvider: (name: string, body: unknown) =>
    request<Provider>(`/v2/providers/${encodeURIComponent(name)}`, { method: 'PUT', body }, jsonBody),
  deleteProvider: (name: string) => del(`/v2/providers/${encodeURIComponent(name)}`),
  // Secrets: one-way. The list returns metadata only; PUT sets the manual
  // override (never the value); DELETE clears it (falling back to env).
  secrets: () => request<{ secrets: Secret[] }>('/v2/secrets', {}, jsonBody).then((r) => r.secrets),
  setSecret: (name: string, value: string) =>
    request<Secret>(`/v2/secrets/${encodeURIComponent(name)}`, { method: 'PUT', body: { value } }, jsonBody),
  deleteSecret: (name: string) => delJson<Secret>(`/v2/secrets/${encodeURIComponent(name)}`),
}
