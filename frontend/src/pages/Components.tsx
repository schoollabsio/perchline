import type { CSSProperties, ReactNode } from 'react'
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
 * A design-system gallery: every primitive is a live React component used across the app.
 * Rendered behind dev mode; gated off in production by the Go server.
 */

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

const TYPE_SPECS: Array<[string, string, CSSProperties, string]> = [
  ['Display', 'A line to land on', { fontFamily: 'var(--lib-font-sans)', fontSize: 32, fontWeight: 700, letterSpacing: '-0.01em', color: 'var(--lib-bright)' }, 'Domine · 700 · 32'],
  ['Heading', 'Full session · agent settled', { fontFamily: 'var(--lib-font-sans)', fontSize: 18, fontWeight: 500, letterSpacing: '0.01em', color: 'var(--lib-bright)' }, 'Domine · 500 · 18'],
  ['Body', 'A moment, a standing line, a place to land.', { fontSize: 14, fontWeight: 500, lineHeight: 1.6, color: 'var(--lib-text)' }, 'Inter · 500 · 14'],
  ['Small', 'operator prompt · inspect · edit', { fontSize: 12, fontWeight: 500, color: 'var(--lib-dim)' }, 'Inter · 500 · 12'],
  ['Eyebrow', 'Operator detail', { fontFamily: 'var(--lib-font-sans)', fontSize: 10, fontWeight: 700, letterSpacing: '0.2em', textTransform: 'uppercase', color: 'var(--lib-accent)' }, 'Domine · 700 · 10 · .2em'],
  ['Mono data', 'a1b2c3d4 · 1.1s · $0.0234', { fontFamily: 'var(--lib-font-mono)', fontSize: 12, fontWeight: 600, letterSpacing: '0.04em', color: 'var(--lib-bright)' }, 'JetBrains Mono · 600 · 12'],
  ['Id line', 'delegate-planner', { fontFamily: 'var(--lib-font-mono)', fontSize: 11, color: 'var(--lib-dim)' }, 'JetBrains Mono · 400 · 11'],
]

function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <section className="lib-section">
      <div className="lib-section-head">
        <span className="lib-section-title">{title}</span>
        {note ? <span className="lib-section-note">{note}</span> : null}
      </div>
      {children}
    </section>
  )
}

export function Components() {
  const [enabled, setEnabled] = useState(true)

  return (
    <div className="components-page">
      <header className="lib-topbar">
        <span className="lib-mark">P</span>
        <span className="lib-wordmark">Perchline</span>
        <span className="lib-sub">Component library</span>
        <div className="lib-right">
          <span className="lib-devpill">dev only · not shipped</span>
          <button type="button" className="lib-back" onClick={() => navigate('/')}>
            ← Back to app
          </button>
        </div>
      </header>

      <main className="lib-main">
        {/* ---- hero ---- */}
        <div className="lib-hero">
          <Eyebrow accent>Design system · live primitives</Eyebrow>
          <h1>Components</h1>
          <p>
            The reusable building blocks of the Perchline UI — every specimen is a live React component,
            not a static mock. Change them here, wire them into the app, and every page moves together.
          </p>
        </div>

        {/* ---- tokens ---- */}
        <Section title="Tokens" note="surface · text · radius">
          <Card bodyPad={false}>
            <div className="lib-card-body">
              <div className="lib-tokens">
                {TOKENS.map(([name, hex]) => (
                  <div key={name} className="lib-token">
                    <span className="lib-token-sw" style={{ background: hex.match(/^#/) ? hex : undefined }}>
                      {!hex.match(/^#/) && <span style={{ display: 'inline-block', width: 12, height: 12, borderRadius: 2, background: 'var(--lib-dim)' }} />}
                    </span>
                    <span className="lib-token-name">{name}</span>
                    <span className="lib-token-hex">{hex}</span>
                  </div>
                ))}
              </div>
            </div>
          </Card>
        </Section>

        <div className="lib-grid">
          {/* ---- typography ---- */}
          <Section title="Typography" note="family · weight · size">
            <Card bodyPad={false}>
              {TYPE_SPECS.map(([label, specimen, style, spec]) => (
                <div key={label} className="lib-type-row">
                  <span className="lib-type-spec">{label}</span>
                  <span className="lib-type-specimen" style={{ display: 'inline-block', ...style }}>{specimen}</span>
                  <span className="lib-type-right">{spec}</span>
                </div>
              ))}
            </Card>
          </Section>

          {/* ---- buttons ---- */}
          <Section title="Buttons" note="primary · ghost · danger">
            <Card>
              <div className="lib-row" style={{ gap: 12 }}>
                <Button variant="primary">+ Invoke operator</Button>
                <Button variant="ghost">Cancel</Button>
                <Button variant="danger">Delete</Button>
              </div>
              <div className="lib-divider" style={{ margin: '14px 0' }} />
              <div className="lib-row" style={{ gap: 12 }}>
                <Button variant="primary" size="sm">Save</Button>
                <Button variant="ghost" size="sm">Edit</Button>
                <Button variant="ghost" size="sm" disabled>Pending</Button>
              </div>
            </Card>
          </Section>

          {/* ---- pills ---- */}
          <Section title="Status pills" note="mono tag · tinted">
            <Card>
              <div className="lib-row" style={{ gap: 8 }}>
                <Pill kind="run">Running</Pill>
                <Pill kind="ok">Healthy</Pill>
                <Pill kind="err">Error</Pill>
              </div>
              <div className="lib-row" style={{ gap: 8, marginTop: 10 }}>
                <Pill kind="pending">Scheduled</Pill>
                <Pill kind="warm">Pending</Pill>
                <Pill kind="muted">Retired</Pill>
              </div>
            </Card>
          </Section>

          {/* ---- chips ---- */}
          <Section title="Chips & tags" note="mono · rounded">
            <Card>
              <div className="lib-row" style={{ gap: 8 }}>
                <Chip>net · read · env</Chip>
                <Chip>cron</Chip>
              </div>
              <div className="lib-row" style={{ gap: 8, marginTop: 10 }}>
                <Chip tone="tool">grep</Chip>
                <Chip tone="tool">write</Chip>
                <Chip tone="warm">warn</Chip>
              </div>
            </Card>
          </Section>

          {/* ---- avatars ---- */}
          <Section title="Avatars" note="circle · letter">
            <Card>
              <div className="lib-row" style={{ gap: 14 }}>
                <Avatar letter="D" color="#6CA9A8" size="sm" />
                <Avatar letter="T" color="#E8C07A" size="md" />
                <Avatar letter="G" color="#5F636C" size="lg" />
              </div>
              <div className="lib-divider" style={{ margin: '14px 0' }} />
              <div className="lib-row" style={{ gap: 0 }}>
                <div className="lib-avatar-stack">
                  <Avatar letter="D" color="#6CA9A8" />
                  <Avatar letter="T" color="#E8C07A" />
                  <Avatar letter="G" color="#5F636C" />
                </div>
                <span className="lib-type-right">3 operators delegated</span>
              </div>
            </Card>
          </Section>

          {/* ---- switch ---- */}
          <Section title="Switch" note="on / off">
            <Card>
              <div className="lib-row" style={{ gap: 22 }}>
                <Switch checked={enabled} onChange={setEnabled} label={`Enabled · ${enabled ? 'yes' : 'no'}`} />
                <Switch checked={false} onChange={() => {}} label="Disabled" />
              </div>
              <div className="lib-divider" style={{ margin: '14px 0' }} />
              <div className="lib-row" style={{ gap: 22 }}>
                <Switch checked={true} onChange={() => {}} label="Auto-approve" />
              </div>
            </Card>
          </Section>

          {/* ---- inputs ---- */}
          <Section title="Inputs" note="focus · mono · disabled">
            <Card>
              <div className="lib-twocol">
                <TextInput label="Operator name" placeholder="delegate-planner" />
                <TextInput label="Cron" mono placeholder="0 9 * * *" defaultValue="0 9 * * *" />
              </div>
              <div style={{ marginTop: 14 }}>
                <Select label="Provider" options={BUILTIN_PROVIDERS} />
              </div>
              <div style={{ marginTop: 14 }}>
                <TextArea label="System prompt" placeholder="Describe the operator's posture…" defaultValue="Summarize 12 days of incident notes. Group by severity; list sev-1s first." />
              </div>
              <div style={{ marginTop: 14 }}>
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
              <p style={{ margin: '0 0 10px', fontSize: 12.5, lineHeight: 1.6, color: 'var(--lib-text)' }}>
                Turns incoming triage into a ranked plan — groups by severity, lists sev-1s first.
              </p>
              <div className="lib-row" style={{ gap: 6 }}>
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
                <input className="lib-input lib-input--mono" defaultValue="ANTHROPIC_API_KEY" />
              </Field>
              <div style={{ marginTop: 14 }}>
                <Field label="Rounds" hint="Max model rounds per run.">
                  <input className="lib-input" defaultValue="5" />
                </Field>
              </div>
            </Card>
          </Section>
        </div>

        <footer className="lib-foot">
          <p>React 19 · Vite · Tailwind 4 — embedded in the Go binary <strong>· dev only</strong></p>
          <p>Primitives are shared with the app · nothing here ships in production</p>
        </footer>
      </main>
    </div>
  )
}
