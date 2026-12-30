import { useState } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { ProvidersGrid } from '../components/ProvidersGrid'
import { ProviderForm } from '../components/ProviderForm'
import { navigate } from '../lib/router'
import { BUILTIN_PROVIDERS } from '../lib/providers'

/** Providers — the shared custom-provider registry as a clickable grid. */
export function Providers() {
  const [creating, setCreating] = useState(false)
  const { data: providers, error, reload } = usePollingResource(() => api.providers(), POLL_INTERVALS.normal)

  return (
    <main className="content">
      {/* Page header: title, count and the add button live on one wrapping row, so
          the header reflows instead of pushing the page into horizontal scroll at
          narrow viewports. */}
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5">
        <h1 className="m-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright">Providers</h1>
        <span className="font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
          {providers ? `${providers.length} custom provider${providers.length === 1 ? '' : 's'}` : 'custom providers'}
        </span>
        <button
          type="button"
          className="cursor-pointer ml-auto h-[34px] shrink-0 rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110"
          onClick={() => setCreating(true)}
        >
          + Add provider
        </button>
      </header>
      <div className="flex flex-col gap-4">
        {error && (
          <div
            className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
            role="alert"
          >
            {error}
          </div>
        )}
        {providers === null && (
          <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading providers…</div>
        )}
        {providers?.length === 0 && !creating && (
          <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">
            No custom providers — operators reference built-ins ({BUILTIN_PROVIDERS.join(', ')}) or models whose provider is inferred.
          </div>
        )}
        {creating && (
          <section className="flex flex-col rounded-[10px] border border-line bg-panel p-[18px]">
            <ProviderForm
              onSaved={() => {
                setCreating(false)
                reload()
              }}
              onCancel={() => setCreating(false)}
            />
          </section>
        )}
        {providers && providers.length > 0 && (
          <ProvidersGrid providers={providers} onOpen={(name) => navigate(`/providers/${encodeURIComponent(name)}`)} />
        )}
      </div>
    </main>
  )
}
