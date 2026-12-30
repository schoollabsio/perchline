import { useState } from 'react'
import { api } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { navigate } from '../lib/router'
import { Avatar } from '../components/library/Avatar'
import { ProviderForm } from '../components/ProviderForm'
import {
  DetailPage,
  DetailHead,
  DetailLayout,
  DetailFact,
  DetailSection,
  DetailEditArea,
  DetailCard,
} from '../components/DetailPage'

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
    <DetailPage to="/providers" label="providers" noun="provider" error={error} loading={!provider}>
      {provider && (
        <DetailCard>
          <DetailHead
            avatar={{ letter: avatarLetter(name), color: discBg, fg: discFg }}
            kicker="Provider"
            title={name}
            subtitle={provider.base_url}
            actions={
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
            }
            status={inUse.length > 0 ? `in use · ${inUse.length}` : undefined}
          />

          {editing ? (
            <DetailEditArea>
              <ProviderForm
                provider={provider}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </DetailEditArea>
          ) : (
            <DetailLayout
              facts={
                <>
                  <DetailFact label="API" mono>
                    {provider.api}
                  </DetailFact>
                  <DetailFact label="Key env" mono>
                    {provider.api_key_env || '—'}
                  </DetailFact>
                  <DetailFact label="Auth">{provider.auth_header ? 'Bearer header' : 'body field'}</DetailFact>
                  <DetailFact label="Models" mono>
                    {provider.models.length}
                  </DetailFact>
                  <DetailFact label="In use by">{inUse.length > 0 ? inUse.join(', ') : '—'}</DetailFact>
                </>
              }
            >
              <DetailSection title="Models" count={`${provider.models.length} registered`}>
                {provider.models.map((m) => (
                  <span key={m.id} className={chipCls} title={m.name ?? m.id}>
                    <Avatar letter={avatarLetter(m.name ?? m.id)} color={discBg} fg={discFg} size="sm" />
                    <span className="truncate">{m.id}</span>
                    {m.context_window != null && <span className={metaChipCls}>{formatContext(m.context_window)}</span>}
                    {m.max_tokens != null && <span className={metaChipCls}>max {Math.round(m.max_tokens / 1024)}k</span>}
                  </span>
                ))}
              </DetailSection>

              {inUse.length > 0 && (
                <DetailSection title="In use by operators" count={String(inUse.length)} last>
                  {inUse.map((id) => (
                    <span key={id} className={`${chipCls} font-mono`}>
                      <span className="truncate">{id}</span>
                    </span>
                  ))}
                </DetailSection>
              )}
            </DetailLayout>
          )}
        </DetailCard>
      )}
    </DetailPage>
  )
}