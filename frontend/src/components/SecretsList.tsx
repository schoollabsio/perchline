import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { api, type Secret } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { secretBadge, secretStatus } from '../lib/secrets'
import { relTimeOf, timeMs } from '../lib/format'
import { errMessage } from '../lib/errors'
import { Avatar } from './library/Avatar'
import { Badge } from './Badge'

/* ---- list styling ----
 * The toolbar, head and rows are styled entirely with utilities: below md the
 * toolbar wraps and each row stacks to a single column (avatar and name on
 * top, the value control, then the status, references and timestamp), and the
 * fixed column head hides with it, so every row fits the viewport at phone
 * widths without a stylesheet media query. From md up the row is the seven-
 * column grid the desktop layout has always used. */

const statusOrder = { manual: 0, env: 1, unset: 2 } as const

/** The row grid: seven columns from md up, a stacked column below md. */
const rowGridCls =
  'md:grid md:grid-cols-[34px_minmax(0,1fr)_minmax(0,1.25fr)_auto_minmax(0,1fr)_auto_16px] md:items-center md:gap-2.5'

/** The column head: same grid as the rows, hidden on phone widths. */
const headCls =
  `hidden font-mono text-[9px] font-bold uppercase tracking-[0.14em] text-dim ${rowGridCls} border-b border-line px-3.5`

/** The filter box: full-width on phone widths, fixed on wider screens. */
const filterBoxCls =
  'flex h-[34px] w-full items-center gap-2 rounded-md border border-line bg-bg-2 px-3 sm:w-[270px]'

/** The filter input itself. */
const filterInputCls =
  'min-w-0 flex-1 bg-transparent font-mono text-[11.5px] tracking-[0.03em] text-bright outline-none placeholder:text-dim disabled:cursor-not-allowed disabled:opacity-45'

/** The sort dropdown. */
const sortCls =
  'h-[34px] cursor-pointer rounded-md border border-line bg-bg-2 px-2.5 font-mono text-[10.5px] tracking-[0.06em] text-bright disabled:cursor-not-allowed disabled:opacity-45'

/** The masked-value pill (the "••••••••" button), both states. */
const dotsBaseCls =
  'flex h-[34px] items-center justify-center rounded-md border bg-bg-2 px-3.5 font-mono text-dim transition-colors duration-150 hover:border-[rgba(178,237,223,0.45)] hover:bg-panel-2 hover:text-bright focus-visible:outline-none focus-visible:border-accent focus-visible:shadow-[0_0_0_3px_rgba(178,237,223,0.18)]'

/** The primary action in the inline editing row. */
const setCls =
  'h-[34px] shrink-0 cursor-pointer rounded-md border-0 bg-accent px-3.5 font-sans text-xs font-bold tracking-[0.03em] text-[#17332E] shadow-[0_0_10px_rgba(178,237,223,0.18)] transition-[filter] hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-40 disabled:shadow-none'

/** The secondary action in the inline editing row. */
const cancelCls =
  'h-[34px] shrink-0 cursor-pointer rounded-md border border-line-2 bg-transparent px-3.5 font-sans text-xs font-semibold tracking-[0.03em] text-dim transition-colors hover:border-dim hover:text-bright disabled:cursor-not-allowed disabled:opacity-40'

/** The save-error line under the editing controls. */
const errorLineCls = 'font-mono text-[10.5px] tracking-[0.03em] text-err md:basis-full'

/** An operator reference chip. */
const chipCls =
  'max-w-[150px] truncate rounded-[7px] border px-2 py-[3px] font-mono text-[9.5px] font-semibold'

/** Secrets list — one row per secret, with inline value editing.
 *
 * Normal mode: a masked "••••••" pill (or "not set" for unset secrets).
 * Click it → the pill disappears, replaced by a password input with Set/Cancel
 * buttons beside it. Enter saves, Escape cancels. Values are never displayed —
 * only presence metadata. Below md the editing controls stack vertically, so
 * they fit the viewport at phone widths. */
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
        (a, b) => statusOrder[secretStatus(a)] - statusOrder[secretStatus(b)] || a.name.localeCompare(b.name),
      )
    else
      list.sort((a, b) => {
        const at = timeMs(a.updated_at)
        const bt = timeMs(b.updated_at)
        if (at === null && bt === null) return a.name.localeCompare(b.name)
        if (at === null) return 1
        if (bt === null) return -1
        return bt - at
      })
    return list
  }, [secrets, filter, sort, editingAny])

  return (
    <>
      <div className="flex flex-wrap items-center gap-2.5">
        <label className={filterBoxCls} title={editingAny ? 'Finish editing to change the view' : undefined}>
          <span aria-hidden="true" className="font-mono text-[11px] text-dim">
            ⌕
          </span>
          <input
            type="text"
            value={filter}
            disabled={editingAny}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter by name…"
            autoComplete="off"
            spellCheck={false}
            aria-label="Filter secrets by name"
            className={filterInputCls}
          />
        </label>
        <select
          value={sort}
          disabled={editingAny}
          onChange={(e) => setSort(e.target.value as 'updated' | 'name' | 'status')}
          aria-label="Sort secrets"
          title={editingAny ? 'Finish editing to change the view' : undefined}
          className={sortCls}
        >
          <option value="updated">Sort: Last updated</option>
          <option value="name">Sort: Name</option>
          <option value="status">Sort: Status</option>
        </select>
        <span className="ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim">
          {rows.length} of {secrets.length}
        </span>
      </div>
      <div aria-hidden="true" className={headCls}>
        <span />
        <span>Name</span>
        <span>Value</span>
        <span>Status</span>
        <span>Referenced by</span>
        <span className="text-right">Last updated</span>
        <span />
      </div>
      <div className="flex flex-col gap-1.5">
        {rows.length === 0 && <div className="rounded-[10px] border border-dashed border-line-2 px-2.5 py-[26px] text-center font-mono text-[10.5px] uppercase tracking-[0.08em] text-dim">
          no secrets match “{filter}”
        </div>}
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

  const { kind, text } = secretBadge(secret)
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
      role={editing ? undefined : 'link'}
      tabIndex={editing ? undefined : 0}
      aria-label={editing ? undefined : `Open secret ${secret.name}`}
      onClick={() => {
        if (!editing) onOpen()
      }}
      onKeyDown={handleRowKeyDown}
      className={`group flex w-full flex-col items-stretch gap-3 rounded-[10px] px-3.5 py-2.5 transition-colors duration-150 focus-visible:outline-none focus-visible:shadow-[0_0_0_3px_rgba(178,237,223,0.18)] md:min-h-[58px] ${rowGridCls} ${
        editing ? 'bg-panel-2' : 'cursor-pointer bg-panel hover:bg-panel-2 focus-visible:bg-panel-2'
      }`}
    >
      <Avatar letter={avatarLetter(secret.name)} color={bg} fg={fg} size="md" />
      <span className="min-w-0">
        <span className="block truncate font-mono text-[13px] font-semibold tracking-[0.02em] text-bright">{secret.name}</span>
        <small className="mt-[3px] block font-mono text-[9.5px] font-normal uppercase tracking-[0.08em] text-dim">{subline}</small>
      </span>

      {editing ? (
        <span
          className="flex min-w-0 flex-col items-stretch gap-2 md:flex-row md:flex-wrap md:items-center"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <input
            ref={inputRef}
            type="password"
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
            className="h-[34px] min-w-0 flex-1 rounded-md border border-accent bg-bg-2 px-3 font-mono text-xs tracking-[0.06em] text-bright shadow-[0_0_0_3px_rgba(178,237,223,0.14)] outline-none placeholder:font-sans placeholder:tracking-[0.02em] placeholder:text-dim"
          />
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              save()
            }}
            disabled={saving || !value.trim()}
            className={setCls}
          >
            {saving ? 'Saving…' : 'Set'}
          </button>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              cancel()
            }}
            disabled={saving}
            className={cancelCls}
          >
            Cancel
          </button>
          {error && (
            <span role="alert" className={errorLineCls}>
              {error}
            </span>
          )}
        </span>
      ) : (
        <button
          type="button"
          aria-label={hasValue ? `Edit value for ${secret.name}` : `Set value for ${secret.name}`}
          title="Click to set a new value"
          onClick={(e) => {
            e.stopPropagation()
            setEditing(true)
          }}
          onKeyDown={(e) => e.stopPropagation()}
          className={`${dotsBaseCls} cursor-pointer ${hasValue ? 'text-xs tracking-[0.2em]' : 'border-dashed text-[10px] uppercase tracking-[0.08em]'}`}
        >
          {hasValue ? '••••••••' : 'not set'}
        </button>
      )}

      <Badge kind={kind}>{text}</Badge>
      <span className="flex min-w-0 flex-wrap items-center gap-[5px]">
        {refs.length > 0 ? (
          <>
            {refs.slice(0, 2).map((id) => (
              <span key={id} className={`${chipCls} border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] text-accent-2`}>
                {id}
              </span>
            ))}
            {refs.length > 2 && <span className={`${chipCls} border-line bg-transparent text-dim`}>+{refs.length - 2}</span>}
          </>
        ) : (
          <span className="font-mono text-[10px] text-dim">—</span>
        )}
      </span>
      <span className="whitespace-nowrap font-mono text-[10.5px] text-dim tabular-nums md:text-right">{relTimeOf(secret.updated_at)}</span>
      <span aria-hidden="true" className="hidden text-center text-[15px] text-dim group-hover:text-bright md:block">
        ›
      </span>
    </div>
  )
}