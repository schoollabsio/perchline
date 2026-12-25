// Typed fetch wrapper for Perchline's /v2 JSON API.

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

// Secret metadata — never the value. Values are stored server-side and
// never returned by any route.
export interface Secret {
  name: string
  has_env: boolean
  has_manual: boolean
  updated_at: string
}

async function delJson<T>(path: string): Promise<T | null> {
  const res = await fetch(path, { method: 'DELETE', headers: { Accept: 'application/json' } })
  if (res.status === 204) return null
  let message = `HTTP ${res.status}`
  try {
    const b = await res.json()
    if (b?.error?.message) message = b.error.message
  } catch {
    // keep the HTTP status as the message
  }
  if (!res.ok) throw new ApiError(res.status, message)
  return (await res.json()) as T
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

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body?.error?.message) message = body.error.message
    } catch {
      // keep the HTTP status as the message
    }
    throw new ApiError(res.status, message)
  }
  return (await res.json()) as T
}

async function put<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'PUT',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const b = await res.json()
      if (b?.error?.message) message = b.error.message
    } catch {
      // keep the HTTP status as the message
    }
    throw new ApiError(res.status, message)
  }
  return (await res.json()) as T
}

async function del(path: string): Promise<void> {
  const res = await fetch(path, { method: 'DELETE', headers: { Accept: 'application/json' } })
  if (res.status === 204) return
  let message = `HTTP ${res.status}`
  try {
    const b = await res.json()
    if (b?.error?.message) message = b.error.message
  } catch {
    // keep the HTTP status as the message
  }
  throw new ApiError(res.status, message)
}

async function post<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const b = await res.json()
      if (b?.error?.message) message = b.error.message
    } catch {
      // keep the HTTP status as the message
    }
    throw new ApiError(res.status, message)
  }
  return (await res.json()) as T
}

export const api = {
  health: () => get<Health>('/v2/health'),
  operators: () => get<OperatorView[]>('/v2/operators'),
  operator: (id: string) => get<OperatorView>(`/v2/operators/${encodeURIComponent(id)}`),
  // Paginate the runs list: newest first. `before` is an RFC 3339 (or date-only)
  // cutoff — only runs started strictly before it are returned.
  runs: (opts: { limit?: number; before?: string } = {}) => {
    const params = new URLSearchParams()
    if (opts.limit !== undefined) params.set('limit', String(opts.limit))
    if (opts.before) params.set('before', opts.before)
    const qs = params.toString()
    return get<Run[]>(`/v2/runs${qs ? `?${qs}` : ''}`)
  },
  run: (id: string) => get<Run>(`/v2/runs/${encodeURIComponent(id)}`),
  events: (id: string) => get<RunEvent[]>(`/v2/runs/${encodeURIComponent(id)}/events`),
  // Invoke an operator from the UI (trigger "http"); returns the reserved run id.
  invoke: (operatorId: string, input: string) =>
    post<{ run_id: string }>(`/v2/operators/${encodeURIComponent(operatorId)}/invoke`, { input }),
  // Stop a pending or running run (POST /v2/runs/{id}/stop). Returns the updated run.
  stop: (id: string) => post<Run>(`/v2/runs/${encodeURIComponent(id)}/stop`, {}),
  // Hot-patch update (PUT /v2/operators/{id}). Presence-based merge: any field present
  // in the body overwrites the stored value; absent fields are preserved.
  // Schedule is special: an object sets it, null or an empty object clears it.
  // The server owns id/source and re-stamps updated_at + re-arms schedules.
  update: (id: string, body: unknown) => put<OperatorView>(`/v2/operators/${encodeURIComponent(id)}`, body),
  // Create or update an operator by id (POST /v2/operators). The server owns id/source
  // and re-arms schedules. 201 when the id is new; 200 when it already exists.
  create: (body: unknown) => post<OperatorView>('/v2/operators', body),
  // Soft-delete an operator (DELETE /v2/operators/{id}): the record and its runs
  // survive in the store, but the operator is hidden from the UI and the API. 204.
  delete: (id: string) => del(`/v2/operators/${encodeURIComponent(id)}`),
  // Shared custom-provider registry (/v2/providers). The list endpoint wraps the array.
  providers: () => get<{ providers: Provider[] }>('/v2/providers').then((r) => r.providers),
  provider: (name: string) => get<Provider>(`/v2/providers/${encodeURIComponent(name)}`),
  createProvider: (body: { name: string; base_url: string; api: string; auth_header?: boolean; api_key_env: string; models: ProviderModel[] }) =>
    post<Provider>('/v2/providers', body),
  updateProvider: (name: string, body: unknown) =>
    put<Provider>(`/v2/providers/${encodeURIComponent(name)}`, body),
  deleteProvider: (name: string) => del(`/v2/providers/${encodeURIComponent(name)}`),
  // Secrets: one-way. The list returns metadata only; PUT sets the manual
  // override (never the value); DELETE clears it (falling back to env).
  secrets: () => get<{ secrets: Secret[] }>('/v2/secrets').then((r) => r.secrets),
  setSecret: (name: string, value: string) =>
    put<Secret>(`/v2/secrets/${encodeURIComponent(name)}`, { value }),
  deleteSecret: (name: string) => delJson<Secret>(`/v2/secrets/${encodeURIComponent(name)}`),
}
