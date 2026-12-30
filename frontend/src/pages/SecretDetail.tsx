import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { secretBadge, secretStatLabels, secretStatValue } from '../lib/secrets'
import { stampOf } from '../lib/format'
import { Avatar } from '../components/library/Avatar'
import { navigate } from '../lib/router'
import { SecretForm } from '../components/SecretForm'
import { Badge } from '../components/Badge'

/* ---- page styling ----
 * The banner, the two-column facts layout, the inline edit area and the reset
 * confirmation are styled entirely with utilities: below md the banner stacks
 * (avatar on top, then the title block, then the controls) and the facts
 * column sits above the main column, so every control fits the viewport at
 * phone widths. From md up the banner is the three-column grid and the layout
 * is the two-column facts/sidebar arrangement. Shared rules (.btn-ghost,
 * .btn-danger, .content, .back-link) are untouched; only this screen's
 * markup changed. */

/** The banner: dark face, avatar + title block + controls. */
const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-4 py-4 md:grid md:grid-cols-[48px_minmax(0,1fr)_auto] md:items-center md:gap-[18px] md:px-[22px] md:py-[18px]'

/** The small uppercase eyebrow above the title. */
const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'

/** The title block under the banner kicker. */
const titleCls = 'm-0 mb-0.5 break-words font-mono text-[18px] font-medium tracking-[0.02em] text-bright'

/** The last-updated line under the title. */
const idLineCls = 'mt-[5px] break-words font-mono text-[11px] tracking-[0.04em] text-dim'

/** The banner controls: buttons on top, badge below, right-aligned. */
const actionsCls = 'flex shrink-0 flex-col items-start gap-2.5 md:items-end'

/** The section head row inside the main column (title + count). */
const sectionHeadCls = 'flex flex-wrap items-center gap-2.5 px-[18px] py-3.5'

/** The section title face. */
const sectionTitleCls = 'font-display text-[15px] font-medium text-bright'

/** The section count face. */
const sectionCountCls = 'ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** One facts row in the sidebar. */
const factCls = 'min-w-0 border-t border-line px-[18px] py-[14px] first:border-t-0'

export function SecretDetail({ secretName }: { secretName: string }) {
  const [editing, setEditing] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [resetting, setResetting] = useState(false)

  const { data, error, reload, setError } = usePollingResource(
    async () => {
      const [secrets, operators] = await Promise.all([api.secrets(), api.operators()])
      return { secret: secrets.find((s) => s.name === secretName) ?? null, operators }
    },
    POLL_INTERVALS.slow,
    { deps: [secretName], clearOnError: true },
  )

  const secret = data?.secret ?? null
  const operators = data?.operators ?? []

  useEffect(() => {
    if (!confirmingReset) return
    const t = setTimeout(() => setConfirmingReset(false), 5000)
    return () => clearTimeout(t)
  }, [confirmingReset])

  const referencedBy = operators.filter((a) => a.permissions?.env?.includes(secretName)).map((a) => a.id)

  const reset = async () => {
    setConfirmingReset(false)
    setResetting(true)
    setError(null)
    try {
      await api.deleteSecret(secretName)
      navigate('/secrets')
    } catch (e) {
      setError(errMessage(e))
      setResetting(false)
    }
  }

  const { kind: badgeKind, text: badgeText } = secretBadge(secret)
  const [discBg, discFg] = avatarPalette(secretName)

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/secrets')}>
        ← Back to secrets
      </button>

      {error && (
        <div
          className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
          role="alert"
        >
          {error}
        </div>
      )}

      {!secret && !error && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading secret…</div>
      )}

      {secret && (
        <div className="overflow-hidden rounded-[10px] border border-line bg-panel">
          <div className={bannerCls}>
            <Avatar letter={avatarLetter(secret.name)} color={discBg} fg={discFg} size="lg" />
            <div className="min-w-0">
              <div className={kickerCls}>Secret</div>
              <h1 className={titleCls}>{secret.name}</h1>
              <div className={idLineCls}>last updated {stampOf(secret.updated_at)}</div>
            </div>
            <div className={actionsCls}>
              <div className="flex flex-wrap items-center justify-start gap-2.5 md:justify-end">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      {secret.has_manual ? 'Replace' : 'Override'}
                    </button>
                    {secret.has_manual && !confirmingReset && (
                      <button type="button" className="btn-danger" onClick={() => setConfirmingReset(true)} disabled={resetting}>
                        Reset
                      </button>
                    )}
                  </>
                )}
              </div>
              <Badge kind={badgeKind}>{badgeText}</Badge>
            </div>
          </div>

          {editing ? (
            <div className="flex flex-col p-[18px]">
              <SecretForm
                secret={secret}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : confirmingReset ? (
            <div className="flex flex-col gap-[11px] p-[18px]">
              <p className="m-0 max-w-[560px] text-[13px] leading-[1.55] text-text">
                {secret.has_env
                  ? 'Clear the manual override and fall back to the environment value?'
                  : 'Clear the manual override — this secret will be unset?'}
              </p>
              <div className="flex flex-wrap items-center justify-end gap-2.5 pt-0.5">
                <button type="button" className="btn-ghost" onClick={() => setConfirmingReset(false)} disabled={resetting}>
                  Cancel
                </button>
                <button type="button" className="btn-danger" onClick={reset} disabled={resetting}>
                  {resetting ? '…' : 'Confirm reset'}
                </button>
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-[220px_minmax(0,1fr)]">
              <aside className="flex min-w-0 flex-col border-b border-line md:border-b-0 md:border-r">
                <div className={factCls}>
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Source</div>
                  <div className="truncate text-[13px] font-semibold text-bright">{badgeText}</div>
                </div>
                <div className={factCls}>
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">{secretStatLabels.fromEnv}</div>
                  <div className="truncate font-mono text-[11px] font-semibold text-bright">{secretStatValue(secret, 'fromEnv')}</div>
                </div>
                <div className={factCls}>
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">{secretStatLabels.manual}</div>
                  <div className="truncate font-mono text-[11px] font-semibold text-bright">{secretStatValue(secret, 'manual')}</div>
                </div>
                <div className={factCls}>
                  <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">Last updated</div>
                  <div className="truncate text-[13px] font-semibold text-bright">{stampOf(secret.updated_at)}</div>
                </div>
              </aside>
              <div className="flex min-w-0 flex-col">
                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Referenced by</span>
                  <span className={sectionCountCls}>
                    {referencedBy.length > 0 ? `${referencedBy.length} operator${referencedBy.length === 1 ? '' : 's'}` : 'none'}
                  </span>
                </div>
                <div className="flex flex-wrap items-start gap-2.5 border-b border-line px-[18px] py-[13px]">
                  {referencedBy.length > 0 ? (
                    referencedBy.map((id) => (
                      <span
                        key={id}
                        className="max-w-full break-words rounded-full border border-line bg-panel-2 px-3 py-[5px] text-center font-mono text-[11px] font-semibold text-bright"
                      >
                        {id}
                      </span>
                    ))
                  ) : (
                    <span className="rounded-lg border border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] px-2.5 py-1 font-mono text-[10px] font-semibold text-accent-2">
                      —
                    </span>
                  )}
                </div>
                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Notes</span>
                </div>
                <div className="min-h-5 border-b border-line px-[18px] py-3.5">
                  <div className="whitespace-pre-wrap break-words font-sans text-[11.5px] leading-[1.7] text-text">
                    Environment values are seeded once at boot. A manual value overrides the environment — pick
                    Override to set one, Reset to fall back. Values are never displayed or returned by the API.
                    Operators see this secret only if they declare it in permissions.env — the key env var of
                    their provider is always passed through.
                  </div>
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}