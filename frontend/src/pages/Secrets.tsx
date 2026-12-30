import { useCallback, useState } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { SecretsList } from '../components/SecretsList'
import { SecretForm } from '../components/SecretForm'
import { navigate } from '../lib/router'

/* ---- page styling ----
 * The header, the explanatory note, the error/loading/empty states and the
 * create card are styled entirely with utilities: every row wraps, so the
 * header reflows at phone widths instead of pushing the page into horizontal
 * scroll. Shared rules (.content, .btn-primary sizing lives on the button
 * itself) are untouched; only this screen's markup changed. */

/** The header row: title, counts and the add button on one wrapping row. */
const headCls = 'flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5'

/** The count sub-line next to the title. */
const subCls = 'font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim'

/** The primary add button: accent face, compact height. */
const addBtnCls =
  'ml-auto h-[34px] shrink-0 cursor-pointer rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold tracking-[0.03em] text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110'

/** The dashed explanatory note under the header. */
const noteCls =
  'rounded-md border border-dashed border-line-2 px-3.5 py-2.5 font-sans text-[10.5px] leading-[1.75] tracking-[0.02em] text-dim'

/** The error banner. */
const errorCls =
  'rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err'

/** The loading / empty line. */
const stateCls = 'px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim'

/** The create-card face. */
const createCardCls = 'flex flex-col rounded-[10px] border border-line bg-panel p-[18px]'

/** Secrets — env-seeded secrets plus manual overrides. Values are never
 *  displayed; only presence and last-touch state. */
export function Secrets() {
  const [creating, setCreating] = useState(false)

  const { data, error, reload } = usePollingResource(
    async () => {
      const [secrets, operators] = await Promise.all([api.secrets(), api.operators()])
      return { secrets, operators }
    },
    POLL_INTERVALS.slow,
  )

  const secrets = data?.secrets ?? null
  const operators = data?.operators ?? []

  const referencedBy = useCallback(
    (name: string): string[] => {
      const out: string[] = []
      for (const a of operators) {
        if (a.permissions?.env?.includes(name)) out.push(a.id)
      }
      return out
    },
    [operators],
  )

  const total = secrets?.length ?? 0
  const manualCount = secrets?.filter((s) => s.has_manual).length ?? 0
  const envCount = secrets?.filter((s) => s.has_env).length ?? 0

  return (
    <main className="content">
      <header className={headCls}>
        <h1 className="m-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright">Secrets</h1>
        <span className={subCls}>
          {secrets ? `${total} secret${total === 1 ? '' : 's'} · ${envCount} from env · ${manualCount} manual` : 'loading…'}
        </span>
        <button type="button" className={addBtnCls} onClick={() => setCreating(true)}>
          + Add secret
        </button>
      </header>
      <div className={noteCls}>
        Environment values are seeded once at boot and used by operators by default. A manual value overrides the environment — pick{' '}
        <strong className="font-bold text-warm">Override</strong> to set one, <strong className="font-bold text-warm">Reset</strong> to fall
        back. Values are never displayed or returned by the API.
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-4">
        {error && (
          <div className={errorCls} role="alert">
            {error}
          </div>
        )}
        {secrets === null && !error && <div className={stateCls}>loading secrets…</div>}
        {secrets?.length === 0 && !creating && <div className={stateCls}>no secrets configured</div>}
        {creating && (
          <section className={createCardCls}>
            <SecretForm
              onSaved={() => {
                setCreating(false)
                reload()
              }}
              onCancel={() => setCreating(false)}
            />
          </section>
        )}
        {secrets && secrets.length > 0 && (
          <SecretsList
            secrets={secrets}
            referencedBy={referencedBy}
            onOpen={(name) => navigate(`/secrets/${encodeURIComponent(name)}`)}
            onChanged={reload}
          />
        )}
      </div>
    </main>
  )
}