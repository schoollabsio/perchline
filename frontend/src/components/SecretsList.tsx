import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { api, type Secret } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from './library/Avatar'
import { Badge, type BadgeKind } from './Badge'
import { errMessage } from '../lib/errors'

function badgeMeta(secret: Secret): { status: 'manual' | 'env' | 'unset'; kind: BadgeKind; text: string } {
  const status = secret.has_manual ? 'manual' : secret.has_env ? 'env' : 'unset'
  const kind: BadgeKind = status === 'manual' ? 'idle' : status === 'env' ? 'run' : 'off'
  const text = status === 'manual' ? 'manual override' : status === 'env' ? 'from env' : 'not set'
  return { status, kind, text }
}

function relUpdated(iso: string): string {
  if (!hasTime(iso)) return 'never'
  const t = new Date(iso)
  const ms = Date.now() - t.getTime()
  const mins = Math.floor(ms / 60000)
  if (mins < 1) return 'just now'
  if (mins < 60) return `${mins}m ago`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours}h ago`
  const days = Math.floor(hours / 24)
  if (days < 30) return `${days}d ago`
  return t.toLocaleDateString()
}

function hasTime(iso: string): boolean {
  if (!iso || iso.startsWith('0001-01-01')) return false
  return !Number.isNaN(new Date(iso).getTime())
}

const statusOrder = { manual: 0, env: 1, unset: 2 } as const

/** Secrets list — one row per secret, with inline value editing.
 *
 * Normal mode: a masked "••••••" pill (or "not set" for unset secrets).
 * Click it → the pill disappears, replaced by a password input with Set/Cancel
 * buttons on its far right. Enter saves, Escape cancels. Values are never
 * displayed — only presence metadata. */
export function SecretsList({
  secrets,
  referencedBy,
  onOpen,
  onChanged,
}: {
  secrets: Secret[]
  referencedBy: (name: string) => string[]
  onOpen?: (name: string) => void
  onChanged: () => void
}) {
  const [filter, setFilter] = useState('')
  const [sort, setSort] = useState<'updated' | 'name' | 'status'>('updated')
  const [editingAny, setEditingAny] = useState(false)

  const rows = useMemo(() => {
    // Editing pins the view: while a row is being edited the filter/sort control
    // are disabled, so the edited row can never unmount out from under the user.
    if (editingAny) return secrets

    const q = filter.trim().toLowerCase()
    const list = secrets.filter((s) => !q || s.name.toLowerCase().includes(q))
    if (sort === 'name') list.sort((a, b) => a.name.localeCompare(b.name))
    else if (sort === 'status')
      list.sort(
        (a, b) => statusOrder[badgeMeta(a).status] - statusOrder[badgeMeta(b).status] || a.name.localeCompare(b.name),
      )
    else
      list.sort((a, b) => {
        const at = hasTime(a.updated_at) ? new Date(a.updated_at).getTime() : null
        const bt = hasTime(b.updated_at) ? new Date(b.updated_at).getTime() : null
        if (at === null && bt === null) return a.name.localeCompare(b.name)
        if (at === null) return 1
        if (bt === null) return -1
        return bt - at
      })
    return list
  }, [secrets, filter, sort, editingAny])

  return (
    <>
      <div className="sl-toolbar">
        <label className="sl-filter" title={editingAny ? 'Finish editing to change the view' : undefined}>
          <span aria-hidden="true">⌕</span>
          <input
            type="text"
            value={filter}
            disabled={editingAny}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter by name…"
            autoComplete="off"
            spellCheck={false}
            aria-label="Filter secrets by name"
          />
        </label>
        <select
          className="sl-sort"
          value={sort}
          disabled={editingAny}
          onChange={(e) => setSort(e.target.value as 'updated' | 'name' | 'status')}
          aria-label="Sort secrets"
          title={editingAny ? 'Finish editing to change the view' : undefined}
        >
          <option value="updated">Sort: Last updated</option>
          <option value="name">Sort: Name</option>
          <option value="status">Sort: Status</option>
        </select>
        <span className="sl-count">{rows.length} of {secrets.length}</span>
      </div>
      <div className="sl-list-head" aria-hidden="true">
        <span />
        <span>Name</span>
        <span>Value</span>
        <span>Status</span>
        <span>Referenced by</span>
        <span className="sl-updated-h">Last updated</span>
        <span />
      </div>
      <div className="sl-list">
        {rows.length === 0 && <div className="sl-empty">no secrets match “{filter}”</div>}
        {rows.map((s) => (
          <SecretRow
            key={s.name}
            secret={s}
            refs={referencedBy(s.name)}
            onOpen={() => onOpen?.(s.name)}
            onSaved={onChanged}
            onEditingChange={setEditingAny}
          />
        ))}
      </div>
    </>
  )
}

function SecretRow({
  secret,
  refs,
  onOpen,
  onSaved,
  onEditingChange,
}: {
  secret: Secret
  refs: string[]
  onOpen: () => void
  onSaved: () => void
  onEditingChange: (editing: boolean) => void
}) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const { kind, text } = badgeMeta(secret)
  const [bg, fg] = avatarPalette(secret.name)
  const hasValue = secret.has_manual || secret.has_env
  const subline = secret.has_manual ? 'manual present' : secret.has_env ? 'env seeded' : 'no value'

  useEffect(() => {
    onEditingChange(editing)
  }, [editing, onEditingChange])

  useEffect(() => {
    if (editing) inputRef.current?.focus()
  }, [editing])

  const cancel = () => {
    setEditing(false)
    setValue('')
    setError(null)
  }

  const save = async () => {
    const v = value.trim()
    if (!v) {
      setError('A value is required')
      return
    }
    setSaving(true)
    setError(null)
    try {
      await api.setSecret(secret.name, v)
      setEditing(false)
      setValue('')
      onSaved()
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setSaving(false)
    }
  }

  const handleRowKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (editing) return
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      onOpen()
    }
  }

  return (
    <div
      className={`sl-row${editing ? ' editing' : ''}`}
      role={editing ? undefined : 'link'}
      tabIndex={editing ? undefined : 0}
      aria-label={editing ? undefined : `Open secret ${secret.name}`}
      onClick={() => {
        if (!editing) onOpen()
      }}
      onKeyDown={handleRowKeyDown}
    >
      <Avatar letter={avatarLetter(secret.name)} color={bg} fg={fg} size="md" />
      <span className="sl-name">
        {secret.name}
        <small>{subline}</small>
      </span>

      {editing ? (
        <span
          className="sl-value"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <input
            ref={inputRef}
            type="password"
            className="sl-input"
            placeholder="paste the new value…"
            autoComplete="off"
            autoFocus
            aria-label={`New value for ${secret.name}`}
            value={value}
            onChange={(e) => {
              setValue(e.target.value)
              setError(null)
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                save()
              }
              if (e.key === 'Escape') {
                e.preventDefault()
                cancel()
              }
            }}
          />
          <button
            type="button"
            className="sl-set"
            onClick={(e) => {
              e.stopPropagation()
              save()
            }}
            disabled={saving || !value.trim()}
          >
            {saving ? 'Saving…' : 'Set'}
          </button>
          <button
            type="button"
            className="sl-cancel"
            onClick={(e) => {
              e.stopPropagation()
              cancel()
            }}
            disabled={saving}
          >
            Cancel
          </button>
          {error && (
            <span className="sl-error" role="alert">
              {error}
            </span>
          )}
        </span>
      ) : (
        <button
          type="button"
          className={`sl-dots${hasValue ? '' : ' muted'}`}
          aria-label={hasValue ? `Edit value for ${secret.name}` : `Set value for ${secret.name}`}
          title="Click to set a new value"
          onClick={(e) => {
            e.stopPropagation()
            setEditing(true)
          }}
          onKeyDown={(e) => e.stopPropagation()}
        >
          {hasValue ? '••••••••' : 'not set'}
        </button>
      )}

      <Badge kind={kind}>{text}</Badge>
      <span className="sl-refs">
        {refs.length > 0 ? (
          <>
            {refs.slice(0, 2).map((id) => (
              <span key={id} className="sl-chip">
                {id}
              </span>
            ))}
            {refs.length > 2 && <span className="sl-chip more">+{refs.length - 2}</span>}
          </>
        ) : (
          <span className="sl-dash">—</span>
        )}
      </span>
      <span className="sl-updated">{relUpdated(secret.updated_at)}</span>
      <span className="sl-chev" aria-hidden="true">
        ›
      </span>
    </div>
  )
}
