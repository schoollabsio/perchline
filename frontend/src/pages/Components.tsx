import type { ReactNode } from 'react'
import { useState } from 'react'
import { navigate } from '../lib/router'
import { Button } from '../components/library/Button'
import { Card } from '../components/library/Card'
import { Chip } from '../components/library/Chip'
import { Eyebrow } from '../components/library/Eyebrow'
import { Avatar } from '../components/library/Avatar'
import { Pill } from '../components/library/Pill'
import { Switch } from '../components/library/Switch'
import { Stat } from '../components/library/Stat'
import { Field, TextInput, TextArea, Select } from '../components/library/Inputs'
import { BUILTIN_PROVIDERS } from '../lib/providers'

/* ---- Perchline component library (dev-only /components) ----
 * A design-system gallery: every specimen is a live React component used across the app.
 * Rendered behind dev mode; gated off in production by the Go server.
 *
 * The page owns its own box model as utilities, on the standard breakpoints
 * (640px, 768px, 1024px), the same way every screen does: one column below
 * sm, two from lg for the specimen grid. The stylesheet keeps only the
 * presentation of the primitives themselves. */

const TOKENS: Array<[string, string]> = [
  ['bg', '#242E36'],
  ['bg-2', '#2E3941'],
  ['panel', '#3F4D56'],
  ['panel-2', '#44535E'],
  ['panel-3', '#4A5A66'],
  ['line', '#55636E'],
  ['line-2', '#62707B'],
  ['text', '#C3CCD2'],
  ['dim', '#B3BFC9'],
  ['muted', '#B3BFC9'],
  ['bright', '#BDE9E3'],
  ['accent', '#B2EDDF'],
  ['accent-2', '#6CA9A8'],
  ['warm', '#E8C07A'],
  ['err', '#FF7A7A'],
  ['r-lg', '10px'],
  ['r-md', '9px'],
  ['r-sm', '6px'],
]

const TYPE_SPECS: Array<[string, string, string, string]> = [
  ['Display', 'A line to land on', 'font-display text-[32px] font-bold tracking-[-0.01em] text-bright', 'Domine · 700 · 32'],
  ['Heading', 'Full session · agent settled', 'font-display text-[18px] font-medium tracking-[0.01em] text-bright', 'Domine · 500 · 18'],
  ['Body', 'A moment, a standing line, a place to land.', 'text-[14px] font-medium leading-[1.6] text-text', 'Inter · 500 · 14'],
  ['Small', 'operator prompt · inspect · edit', 'text-[12px] font-medium text-dim', 'Inter · 500 · 12'],
  ['Eyebrow', 'Operator detail', 'font-display text-[10px] font-bold tracking-[0.2em] uppercase text-accent', 'Domine · 700 · 10 · .2em'],
  ['Mono data', 'a1b2c3d4 · 1.1s · $0.0234', 'font-mono text-[12px] font-semibold tracking-[0.04em] text-bright', 'JetBrains Mono · 600 · 12'],
  ['Id line', 'delegate-planner', 'font-mono text-[11px] text-dim', 'JetBrains Mono · 400 · 11'],
]

/** The raw input box: same box model the TextInput primitive declares. */
const INPUT_BOX = 'w-full px-[11px] py-[9px]'

function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col">
      <div className="flex items-baseline justify-between gap-3 px-0.5 pb-2.5">
        <span className="font-display text-[18px] font-medium tracking-[0.04em] text-bright">{title}</span>
        {note ? <span className="whitespace-nowrap font-mono text-[9.5px] uppercase tracking-[0.08em] text-dim">{note}</span> : null}
      </div>
      {children}
    </section>
  )
}

export function Components() {
  const [enabled, setEnabled] = useState(true)

  return (
    <div className="min-h-0 flex-1 overflow-y-auto bg-fixed bg-[repeating-linear-gradient(45deg,var(--lib-bg)_0_2px,var(--lib-bg-2)_2px_4px)] font-sans text-text antialiased">
      <header className="sticky top-0 z-10 flex h-16 items-center gap-[14px] border-b border-line bg-bg-2 px-[26px]">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-accent text-[15px] font-extrabold text-[#17332E]">P</span>
        <span className="font-display text-[17px] font-bold tracking-[0.01em] text-bright">Perchline</span>
        <span className="border-l border-line pl-[14px] text-[10px] font-bold uppercase tracking-[0.16em] text-dim">Component library</span>
        <div className="ml-auto flex items-center gap-3">
          <span className="inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-full border border-[rgba(232,192,122,0.4)] bg-[rgba(232,192,122,0.12)] px-2.5 font-mono text-[9px] font-bold uppercase tracking-[0.12em] text-warm">
            dev only · not shipped
          </span>
          <button
            type="button"
            className="shrink-0 cursor-pointer border-0 bg-transparent font-mono text-[10px] font-semibold uppercase tracking-[0.12em] text-dim transition-colors duration-150 hover:text-bright"
            onClick={() => navigate('/')}
          >
            ← Back to app
          </button>
        </div>
      </header>

      <main className="mx-auto flex max-w-[1180px] flex-col gap-[30px] px-7 pt-9 pb-16">
        {/* ---- hero ---- */}
        <div>
          <Eyebrow accent>Design system · live primitives</Eyebrow>
          <h1 className="mt-2 mb-2.5 font-display text-[32px] font-bold tracking-[-0.01em] text-bright">Components</h1>
          <p className="m-0 max-w-[640px] text-[14px] leading-[1.62] text-text">
            The reusable building blocks of the Perchline UI — every specimen is a live React component,
            not a static mock. Change them here, wire them into the app, and every page moves together.
          </p>
        </div>

        {/* ---- tokens ---- */}
        <Section title="Tokens" note="surface · text · radius">
          <Card bodyPad={false}>
            <div className="lib-card-body grid grid-cols-[repeat(auto-fill,minmax(196px,1fr))] gap-2.5 px-3.5 py-3">
              {TOKENS.map(([name, hex]) => (
                <div key={name} className="flex items-center gap-2.5 rounded-[9px] border border-line bg-bg-2 px-3 py-2.5">
                  <span
                    className="h-[26px] w-[26px] shrink-0 rounded-[6px] border border-line-2"
                    style={{ background: hex.match(/^#/) ? hex : undefined }}
                  >
                    {!hex.match(/^#/) && <span className="inline-block h-3 w-3 rounded-[2px] bg-dim" />}
                  </span>
                  <span className="font-mono text-[10px] font-bold uppercase tracking-[0.08em] text-bright">{name}</span>
                  <span className="ml-auto whitespace-nowrap font-mono text-[9.5px] tracking-[0.05em] text-dim">{hex}</span>
                </div>
              ))}
            </div>
          </Card>
        </Section>

        <div className="grid grid-cols-1 gap-[22px] lg:grid-cols-2">
          {/* ---- typography ---- */}
          <Section title="Typography" note="family · weight · size">
            <Card bodyPad={false}>
              {TYPE_SPECS.map(([label, specimen, cls, spec]) => (
                <div key={label} className="flex items-center gap-[18px] border-b border-line px-[18px] py-[13px] last:border-b-0">
                  <span className="shrink-0 basis-[88px] text-[9px] font-bold uppercase tracking-[0.16em] text-dim">{label}</span>
                  <span className={`min-w-0 flex-auto ${cls}`}>{specimen}</span>
                  <span className="shrink-0 font-mono text-[9.5px] tracking-[0.05em] text-dim">{spec}</span>
                </div>
              ))}
            </Card>
          </Section>

          {/* ---- buttons ---- */}
          <Section title="Buttons" note="primary · ghost · danger">
            <Card>
              <div className="flex flex-wrap items-center gap-3">
                <Button variant="primary">+ Invoke operator</Button>
                <Button variant="ghost">Cancel</Button>
                <Button variant="danger">Delete</Button>
              </div>
              <div className="my-[14px] h-px bg-line" />
              <div className="flex flex-wrap items-center gap-3">
                <Button variant="primary" size="sm">Save</Button>
                <Button variant="ghost" size="sm">Edit</Button>
                <Button variant="ghost" size="sm" disabled>Pending</Button>
              </div>
            </Card>
          </Section>

          {/* ---- pills ---- */}
          <Section title="Status pills" note="mono tag · tinted">
            <Card>
              <div className="flex flex-wrap items-center gap-2">
                <Pill kind="run">Running</Pill>
                <Pill kind="ok">Healthy</Pill>
                <Pill kind="err">Error</Pill>
              </div>
              <div className="mt-[10px] flex flex-wrap items-center gap-2">
                <Pill kind="pending">Scheduled</Pill>
                <Pill kind="warm">Pending</Pill>
                <Pill kind="muted">Retired</Pill>
              </div>
            </Card>
          </Section>

          {/* ---- chips ---- */}
          <Section title="Chips & tags" note="mono · rounded">
            <Card>
              <div className="flex flex-wrap items-center gap-2">
                <Chip>net · read · env</Chip>
                <Chip>cron</Chip>
              </div>
              <div className="mt-[10px] flex flex-wrap items-center gap-2">
                <Chip tone="tool">grep</Chip>
                <Chip tone="tool">write</Chip>
                <Chip tone="warm">warn</Chip>
              </div>
            </Card>
          </Section>

          {/* ---- avatars ---- */}
          <Section title="Avatars" note="circle · letter">
            <Card>
              <div className="flex flex-wrap items-center gap-[14px]">
                <Avatar letter="D" color="#6CA9A8" size="sm" />
                <Avatar letter="T" color="#E8C07A" size="md" />
                <Avatar letter="G" color="#5F636C" size="lg" />
              </div>
              <div className="my-[14px] h-px bg-line" />
              <div className="flex items-center">
                <div className="flex">
                  <Avatar letter="D" color="#6CA9A8" className="shadow-[0_0_0_2px_var(--color-panel)]" />
                  <Avatar letter="T" color="#E8C07A" className="-ml-2.5 shadow-[0_0_0_2px_var(--color-panel)]" />
                  <Avatar letter="G" color="#5F636C" className="-ml-2.5 shadow-[0_0_0_2px_var(--color-panel)]" />
                </div>
                <span className="shrink-0 font-mono text-[9.5px] tracking-[0.05em] text-dim">3 operators delegated</span>
              </div>
            </Card>
          </Section>

          {/* ---- switch ---- */}
          <Section title="Switch" note="on / off">
            <Card>
              <div className="flex flex-wrap items-center gap-[22px]">
                <Switch checked={enabled} onChange={setEnabled} label={`Enabled · ${enabled ? 'yes' : 'no'}`} />
                <Switch checked={false} onChange={() => {}} label="Disabled" />
              </div>
              <div className="my-[14px] h-px bg-line" />
              <div className="flex flex-wrap items-center gap-[22px]">
                <Switch checked={true} onChange={() => {}} label="Auto-approve" />
              </div>
            </Card>
          </Section>

          {/* ---- inputs ---- */}
          <Section title="Inputs" note="focus · mono · disabled">
            <Card>
              <div className="grid grid-cols-1 gap-[14px] sm:grid-cols-2">
                <TextInput label="Operator name" placeholder="delegate-planner" />
                <TextInput label="Cron" mono placeholder="0 9 * * *" defaultValue="0 9 * * *" />
              </div>
              <div className="mt-[14px]">
                <Select label="Provider" options={BUILTIN_PROVIDERS} />
              </div>
              <div className="mt-[14px]">
                <TextArea label="System prompt" placeholder="Describe the operator's posture…" defaultValue="Summarize 12 days of incident notes. Group by severity; list sev-1s first." />
              </div>
              <div className="mt-[14px]">
                <TextInput label="Disabled" placeholder="unavailable" disabled />
              </div>
            </Card>
          </Section>

          {/* ---- card sample ---- */}
          <Section title="Card" note="head · body · foot">
            <Card
              head={
                <>
                  <Avatar letter="D" color="#6CA9A8" size="sm" />
                  <span>Delegate Planner</span>
                  <Pill kind="run">Running</Pill>
                </>
              }
              foot={
                <>
                  <span>cron · daily 09:00</span>
                  <Button variant="ghost" size="sm">Edit →</Button>
                </>
              }
            >
              <p className="mb-[10px] mt-0 text-[12.5px] leading-[1.6] text-text">
                Turns incoming triage into a ranked plan — groups by severity, lists sev-1s first.
              </p>
              <div className="flex flex-wrap items-center gap-1.5">
                <Chip tone="tool">grep</Chip>
                <Chip>net · read · env</Chip>
              </div>
            </Card>
          </Section>

          {/* ---- stats ---- */}
          <Section title="Facts" note="label · value">
            <Card bodyPad={false}>
              <Stat label="Model" value="sonnet-4" />
              <Stat label="Provider" value="anthropic" />
              <Stat label="Next" value="2026-12-12 09:00" accent />
            </Card>
          </Section>

          {/* ---- form helpers: field + hint ---- */}
          <Section title="Fields" note="label + hint">
            <Card>
              <Field label="Env var" hint="Only declared env is passed to the operator.">
                <input className={`lib-input lib-input--mono ${INPUT_BOX}`} defaultValue="ANTHROPIC_API_KEY" />
              </Field>
              <div className="mt-[14px]">
                <Field label="Rounds" hint="Max model rounds per run.">
                  <input className={`lib-input ${INPUT_BOX}`} defaultValue="5" />
                </Field>
              </div>
            </Card>
          </Section>
        </div>

        <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-line px-0.5 pt-[18px] pb-1">
          <p className="m-0 font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
            React 19 · Vite · Tailwind 4 — embedded in the Go binary <strong className="font-semibold text-accent">· dev only</strong>
          </p>
          <p className="m-0 font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
            Primitives are shared with the app · nothing here ships in production
          </p>
        </footer>
      </main>
    </div>
  )
}