import { useEffect, useState } from 'react'
import { api, type LineView, type OperatorView } from '../lib/api'
import { errMessage } from '../lib/errors'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { navigate } from '../lib/router'
import { Avatar } from './library/Avatar'
import { LineForm } from './LineForm'
import { LineRoster } from './LineRoster'

const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-[22px] py-[18px] xl:grid xl:grid-cols-[48px_minmax(0,1fr)_auto] xl:items-center xl:gap-[18px]'
const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'
const titleCls = 'mb-0.5 break-words font-display text-[22px] font-medium tracking-[0.01em] text-bright'
const idLineCls = 'mt-[5px] break-words font-mono text-[11px] tracking-[0.04em] text-dim'
const descCls = 'mb-0 mt-[9px] max-w-[560px] whitespace-pre-wrap break-words text-[11.5px] leading-[1.55] text-dim'
const sectionHeadCls = 'flex items-center gap-2.5 px-[18px] py-3.5'
const sectionTitleCls = 'font-display text-[15px] font-medium text-bright'
const sectionCountCls = 'ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'
const linkCls = 'cursor-pointer rounded-md border border-line bg-panel-2 px-2.5 py-1.5 text-left font-mono text-[11px] text-bright hover:border-accent'

/** The detail half of the Lines workspace, also used by the standalone route. */
export function LineDetailPanel({
  line,
  lines,
  operators,
  onReload,
  onError,
  onDeleted,
}: {
  line: LineView
  lines: LineView[]
  operators: OperatorView[]
  onReload: () => void
  onError: (message: string) => void
  onDeleted: () => void
}) {
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    setEditing(false)
    setDeleting(false)
  }, [line.id])

  const deleteLine = async () => {
    const name = line.name ?? line.id
    if (!window.confirm(`Delete Line "${name}"? Its operators become unassigned and its direct children move to this Line's parent.`)) return
    setDeleting(true)
    try {
      await api.deleteLine(line.id)
      onDeleted()
    } catch (e) {
      onError(errMessage(e))
      setDeleting(false)
    }
  }

  const name = line.name || line.id
  const [discBg, discFg] = avatarPalette(line.id)
  const lineById = new Map(lines.map((candidate) => [candidate.id, candidate]))
  const operatorIds = line.operator_ids ?? []
  const childLineIds = line.child_line_ids ?? []

  return (
    <div className="min-w-0 overflow-hidden rounded-[10px] border border-line bg-panel" data-testid="line-detail-panel">
      <div className={bannerCls}>
        <Avatar letter={avatarLetter(name)} color={discBg} fg={discFg} size="lg" />
        <div className="min-w-0">
          <div className={kickerCls}>Line · organizational</div>
          <h2 className={titleCls}>{name}</h2>
          <div className={idLineCls}>{line.id}</div>
          {line.description && <p className={descCls}>{line.description}</p>}
        </div>
        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2.5">
          {editing ? (
            <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>Cancel</button>
          ) : (
            <>
              <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>Edit</button>
              <button type="button" className="btn-danger" onClick={deleteLine} disabled={deleting}>
                {deleting ? 'Deleting…' : 'Delete'}
              </button>
            </>
          )}
        </div>
      </div>

      {editing ? (
        <div className="flex flex-col p-[18px]">
          <LineForm
            line={line}
            lines={lines}
            operators={operators}
            onSaved={() => {
              setEditing(false)
              onReload()
            }}
            onCancel={() => setEditing(false)}
          />
        </div>
      ) : (
        <div className="grid grid-cols-1 xl:grid-cols-[220px_minmax(0,1fr)]">
          <aside className="flex min-w-0 flex-col border-b border-line xl:border-b-0 xl:border-r">
            <div className="min-w-0 border-t border-line px-[18px] py-[14px] first:border-t-0">
              <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Output contract</div>
              <div className="whitespace-pre-wrap break-words text-[13px] font-semibold text-bright">{line.output || '—'}</div>
            </div>
            <div className="min-w-0 border-t border-line px-[18px] py-[14px]">
              <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Lead operator</div>
              <div className="break-words font-mono text-[11px] font-semibold text-bright">{line.lead_operator_id || '—'}</div>
            </div>
            <div className="min-w-0 border-t border-line px-[18px] py-[14px]">
              <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Parent Line</div>
              <div className="break-words font-mono text-[11px] font-semibold text-bright">{line.parent_line_id || '—'}</div>
            </div>
          </aside>
          <div className="flex min-w-0 flex-col">
            <div className={sectionHeadCls}>
              <span className={sectionTitleCls}>Operators</span>
              <span className={sectionCountCls}>{operatorIds.length} member{operatorIds.length === 1 ? '' : 's'}</span>
            </div>
            <div className="border-b border-line px-[18px] py-[13px]">
              <LineRoster
                operatorIds={operatorIds}
                operators={operators}
                emptyLabel="No operators — membership is optional."
              />
            </div>
            <div className={sectionHeadCls}>
              <span className={sectionTitleCls}>Child Lines</span>
              <span className={sectionCountCls}>{childLineIds.length} child{childLineIds.length === 1 ? '' : 'ren'}</span>
            </div>
            <div className="flex flex-wrap items-start gap-2.5 px-[18px] py-[13px]">
              {childLineIds.length > 0 ? childLineIds.map((id) => {
                const child = lineById.get(id)
                return (
                  <button key={id} type="button" className={linkCls} onClick={() => navigate(`/lines/${encodeURIComponent(id)}`)}>
                    {child?.name ? `${child.name} (${id})` : id}
                  </button>
                )
              }) : <span className="font-mono text-[11px] text-dim">No child Lines.</span>}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
