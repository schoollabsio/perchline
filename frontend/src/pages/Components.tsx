import { GhostButton } from '../components/GhostButton'
import { Badge } from '../components/Badge'
import { TriggerPill } from '../components/TriggerPill'
import { StatusDot } from '../components/StatusDot'
import { Toggle } from '../components/Toggle'

// MVP·01 — Frontend foundation: tokens · typography · components.
// Live view: the components below are the real React components the app uses.

const TOKENS: Array<[string, string]> = [
  ['bg', '#07090c'],
  ['panel', '#0d1116'],
  ['panel-2', '#10161d'],
  ['panel-3', '#121923'],
  ['line', '#1b222b'],
  ['dim', '#4f5a66'],
  ['text', '#8b97a2'],
  ['bright', '#e9eef2'],
  ['accent', '#3cf0c4'],
  ['error', '#ff4d6d'],
  ['idle', '#ffb454'],
]

const TYPE_SPECS: Array<[string, string, string, string]> = [
  // [label, specimen, spec, className]
  ['Display', 'Agent Traffic Control', 'Inter · 700 · 14 · uppercase', 'specimen-display'],
  ['Heading', 'Inbox digest ready', 'Inter · 700 · 13', 'specimen-head'],
  ['Body', 'Surface agents, runs and live session traces.', 'Inter · 500 · 11', 'specimen-body'],
  ['Data', 'a1b2c3d4 · 1.1s · $0.002', 'JetBrains Mono · 600 · 10.5', 'specimen-data'],
]

export function Components() {
  return (
    <main className="content">
      <div className="std-body">
        {/* ---- tokens ---- */}
        <div className="std-col">
          <div className="std-kicker">Tokens</div>
          <div className="tok-grid">
            {TOKENS.map(([name, hex]) => (
              <div key={name} className="tok">
                <span className="sw" style={{ background: hex }} />
                <span className="tn">{name}</span>
                <span className="tv">{hex}</span>
              </div>
            ))}
          </div>
          <div className="std-note">Dark theme · one accent · mono for data · magenta reserved for the status rail</div>
        </div>

        {/* ---- typography + components ---- */}
        <div className="std-col">
          <div className="std-kicker">Typography</div>
          {TYPE_SPECS.map(([label, specimen, spec, cls]) => (
            <div key={label} className="type-row">
              <span className="tt-s">{label}</span>
              <span className={`tt-r ${cls}`}>{specimen}</span>
              <span className="tt-spec">{spec}</span>
            </div>
          ))}

          <div className="std-kicker std-kicker-gap">Components</div>
          <div className="comp-row">
            <span className="tt-s">Ghost</span>
            <GhostButton>Ghost</GhostButton>
          </div>
          <div className="comp-row">
            <span className="tt-s">Badges</span>
            <Badge kind="ok">ok</Badge>
            <Badge kind="run">running</Badge>
            <Badge kind="err">error</Badge>
            <Badge kind="idle">timeout</Badge>
            <Badge kind="off">missed</Badge>
          </div>
          <div className="comp-row">
            <span className="tt-s">Triggers</span>
            <TriggerPill trigger="webhook" />
            <TriggerPill trigger="http" />
            <TriggerPill trigger="schedule" />
          </div>
          <div className="comp-row">
            <span className="tt-s">Status dots</span>
            <StatusDot kind="ok" />
            <StatusDot kind="run" />
            <StatusDot kind="err" />
            <StatusDot kind="idle" />
            <StatusDot kind="off" />
          </div>
          <div className="comp-row">
            <span className="tt-s">Toggle</span>
            <Toggle defaultChecked={true} label="Demo toggle" />
          </div>
          <div className="comp-row">
            <span className="tt-s">Tabs</span>
            <nav className="tabs" role="presentation" style={{ height: 'auto' }}>
              <span className="tab active" style={{ cursor: 'default' }}>Inspector</span>
            </nav>
          </div>
        </div>
      </div>

      <div className="std-foot">
        React 19 · Vite · Tailwind 4 — static build embedded in the Go binary (embed.FS) · <b>no framework bloat</b>
      </div>
    </main>
  )
}
