import { useState } from 'react'
import { api } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { navigate } from '../lib/router'
import { ProviderForm } from '../components/ProviderForm'

/* ---- page styling ----
 * The banner, the two-column facts layout and the inline edit area are styled
 * entirely with utilities: below md the banner stacks (avatar on top, then the
 * title block, then the controls right-aligned) and the facts column sits above
 * the models / in-use sections, so every control fits the viewport at phone
 * widths. From md up the banner is a three-column grid and the layout is the
 * two-column facts/sidebar arrangement. */

/** The banner card: dark face, avatar + title block + controls. */
const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-[22px] py-[18px] md:grid md:grid-cols-[48px_minmax(0,1fr)_auto] md:items-center md:gap-[18px]'

const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'

const titleCls = 'mb-0.5 break-words font-display text-[22px] font-medium tracking-[0.01em] text-bright'

const idLineCls = 'mt-[5px] break-words font-mono text-[11px] tracking-[0.04em] text-dim'

const actionsCls = 'flex shrink-0 flex-col items-end gap-2.5'

const sectionHeadCls = 'flex items-center gap-2.5 px-[18px] py-3.5'

const sectionTitleCls = 'font-display text-[15px] font-medium text-bright'

const sectionCountCls = 'ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** A model / operator chip: an avatar (optional) and the id, on a pill. */
const chipCls =
  'inline-flex max-w-full items-center gap-2 rounded-full border border-line bg-panel-2 py-[5px] pl-1.5 pr-3 text-[11px] font-semibold text-bright'

/** The small monospace meta chip nested inside a model chip (context window, max tokens). */
const metaChipCls =
  'whitespace-nowrap rounded-lg border border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] px-[7px] py-0.5 font-mono text-[10px] font-semibold text-accent-2'

function formatContext(n?: number): string {
  if (n == null) return '—'
  return `${Math.round(n / 1024)}k`
}

export function ProviderDetail({ providerName }: { providerName: string }) {
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const { data: provider, error, reload, setError } = usePollingResource(
    () => api.provider(providerName),
    POLL_INTERVALS.normal,
    { deps: [providerName], clearOnError: true },
  )

  const inUse = provider?.in_use_by ?? []

  const deleteProvider = async () => {
    if (!provider || inUse.length > 0) return
    if (!window.confirm(`Delete provider "${provider.name}"? Operators referencing it will fail to launch.`)) return
    setDeleting(true)
    setError(null)
    try {
      await api.deleteProvider(provider.name)
      navigate('/providers')
    } catch (e) {
      setError(errMessage(e))
      setDeleting(false)
    }
  }

  const name = provider?.name ?? providerName
  const [discBg, discFg] = avatarPalette(provider?.name ?? providerName)

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/providers')}>
        ← Back to providers
      </button>

      {error && (
        <div
          className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
          role="alert"
        >
          {error}
        </div>
      )}

      {!provider && !error && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading provider…</div>
      )}

      {provider && (
        <div className="overflow-hidden rounded-[10px] border border-line bg-panel">
          <div className={bannerCls}>
            <Avatar letter={avatarLetter(name)} color={discBg} fg={discFg} size="lg" />
            <div className="min-w-0">
              <div className={kickerCls}>Provider</div>
              <h1 className={titleCls}>{name}</h1>
              <div className={idLineCls}>{provider.base_url}</div>
            </div>
            <div className={actionsCls}>
              <div className="flex flex-wrap items-center justify-end gap-2.5">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      Edit
                    </button>
                    <button
                      type="button"
                      className="btn-danger"
                      onClick={deleteProvider}
                      disabled={deleting || inUse.length > 0}
                      title={inUse.length > 0 ? `In use by ${inUse.join(', ')}` : undefined}
                    >
                      {deleting ? 'Deleting…' : 'Delete'}
                    </button>
                  </>
                )}
              </div>
              {inUse.length > 0 && (
                <span className="whitespace-nowrap font-mono text-[9px] font-semibold uppercase tracking-[0.08em] text-dim">
                  in use · {inUse.length}
                </span>
              )}
            </div>
          </div>

          {editing ? (
            <div className="flex flex-col p-[18px]">
              <ProviderForm
                provider={provider}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-[220px_minmax(0,1fr)]">
              <aside className="flex min-w-0 flex-col border-b border-line md:border-b-0 md:border-r">
                <div className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px] first:border-t-0">
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">API</div>
                  <div className="truncate font-mono text-[11px] font-semibold text-bright">{provider.api}</div>
                </div>
                <div className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px]">
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Key env</div>
                  <div className="truncate font-mono text-[11px] font-semibold text-bright">
                    {provider.api_key_env || '—'}
                  </div>
                </div>
                <div className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px]">
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Auth</div>
                  <div className="truncate text-[13px] font-semibold text-bright">
                    {provider.auth_header ? 'Bearer header' : 'body field'}
                  </div>
                </div>
                <div className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px]">
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Models</div>
                  <div className="truncate font-mono text-[11px] font-semibold text-bright">{provider.models.length}</div>
                </div>
                <div className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px]">
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">In use by</div>
                  <div className="break-words text-[13px] font-semibold text-bright">
                    {inUse.length > 0 ? inUse.join(', ') : '—'}
                  </div>
                </div>
              </aside>
              <div className="flex min-w-0 flex-col">
                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Models</span>
                  <span className={sectionCountCls}>{provider.models.length} registered</span>
                </div>
                <div className="flex flex-wrap items-start gap-2.5 border-b border-line px-[18px] py-[13px]">
                  {provider.models.map((m) => (
                    <span key={m.id} className={chipCls} title={m.name ?? m.id}>
                      <Avatar letter={avatarLetter(m.name ?? m.id)} color={discBg} fg={discFg} size="sm" />
                      <span className="truncate">{m.id}</span>
                      {m.context_window != null && <span className={metaChipCls}>{formatContext(m.context_window)}</span>}
                      {m.max_tokens != null && <span className={metaChipCls}>max {Math.round(m.max_tokens / 1024)}k</span>}
                    </span>
                  ))}
                </div>

                {inUse.length > 0 && (
                  <>
                    <div className={sectionHeadCls}>
                      <span className={sectionTitleCls}>In use by operators</span>
                      <span className={sectionCountCls}>{inUse.length}</span>
                    </div>
                    <div className="flex flex-wrap items-start gap-2.5 border-b border-line px-[18px] py-[13px]">
                      {inUse.map((id) => (
                        <span key={id} className={`${chipCls} font-mono`}>
                          <span className="truncate">{id}</span>
                        </span>
                      ))}
                    </div>
                  </>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
