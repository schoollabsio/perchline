import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { usePathname } from '../lib/router'
import { loadChat, resetChat, sendChat, approveProposal, type ChatHistory, type ChatMessage, type ChatToolResult, type ChatEvent, type Proposal } from '../lib/chat'

function renderMarkdown(text: string): string {
  const raw = marked.parse(text, { async: false }) as string
  return DOMPurify.sanitize(raw, {
    ALLOWED_TAGS: [
      'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
      'p', 'br', 'hr',
      'strong', 'em', 'del', 'code', 'pre',
      'ul', 'ol', 'li',
      'blockquote', 'a', 'span', 'div',
    ],
    ALLOWED_ATTR: ['href', 'title'],
  })
}

/** Floating right-side chat drawer. Rendered in App.tsx. */
export function ChatDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const path = usePathname()
  const [history, setHistory] = useState<ChatHistory>({ messages: [] })
  const [providers, setProviders] = useState<{ name: string; models: { id: string }[] }[]>([])
  const [provider, setProvider] = useState('')
  const [model, setModel] = useState('')
  const [draft, setDraft] = useState('')
  const [streaming, setStreaming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [expandedTool, setExpandedTool] = useState<string | null>(null)
  const [pendingTools, setPendingTools] = useState<Array<{ id: string; name: string; description: string; result?: any }>>([])

  // Load providers once.
  useEffect(() => {
    api.providers().then((ps) => setProviders(ps)).catch(() => setProviders([]))
  }, [])

  // Load history each time the drawer opens (and reset pending state).
  useEffect(() => {
    if (!open) return
    loadChat()
      .then((h) => {
        setHistory(h)
        if (h.provider) setProvider(h.provider)
        if (h.model) setModel(h.model)
      })
      .catch(() => setHistory({ messages: [] }))
    setError(null)
    setPendingTools([])
    setExpandedTool(null)
  }, [open])

  // Default provider/model once providers are known.
  useEffect(() => {
    if (!provider && providers.length > 0) setProvider(providers[0].name)
  }, [providers, provider])
  useEffect(() => {
    const p = providers.find((x) => x.name === provider)
    if (p && !p.models.some((m) => m.id === model)) setModel(p.models[0]?.id ?? '')
  }, [providers, provider, model])

  const pageContext = () => {
    const segs = path.split('/').filter(Boolean)
    const route = segs[0] ?? 'inspector'
    return { route, path, entity: segs.slice(1) }
  }

  const send = async () => {
    const content = draft.trim()
    if (!content || streaming || !provider || !model) return
    setDraft('')
    setStreaming(true)
    setError(null)
    setPendingTools([])
    setExpandedTool(null)

    const userMsg = { role: 'user' as const, content, created_at: new Date().toISOString() }
    setHistory((h) => ({ ...h, messages: [...h.messages, userMsg] }))

    let assistantContent = ''
    const toolCalls: { id: string; name: string; description: string; result?: any }[] = []

    const onEvent = (ev: ChatEvent) => {
      if (ev.type === 'start') { /* noop */ }
      else if (ev.type === 'tool') {
        toolCalls.push({ id: ev.id, name: ev.name, description: ev.description, result: ev.result })
        setPendingTools(toolCalls.slice())
      } else if (ev.type === 'message') {
        assistantContent = ev.content
      } else if (ev.type === 'error') {
        setError(ev.message)
      } else if (ev.type === 'compacted') {
        loadChat().then(setHistory).catch(() => {})
      } else if (ev.type === 'proposal') {
        // A mutation was staged — refetch to show the pending proposal card.
        loadChat().then(setHistory).catch(() => {})
      } else if (ev.type === 'done') {
        // History is persisted server-side; refetch to be safe.
      }
    }

    try {
      await sendChat({ provider, model, content, page: pageContext(), onEvent })
      // Fetch authoritative history.
      const h = await loadChat()
      setHistory(h)
    } catch (err: any) {
      setError(err?.message ?? String(err))
    } finally {
      setStreaming(false)
      setPendingTools([])
    }
  }

  const onReset = async () => {
    try {
      const h = await resetChat()
      setHistory(h)
      setError(null)
    } catch { setError('reset failed') }
  }

  const onApprove = async (p: Proposal, action: 'apply' | 'reject') => {
    setError(null)
    try {
      const res = await approveProposal(p.id, action)
      const h = await loadChat()
      setHistory(h)
      if (res.error) setError(`Proposal failed: ${res.error}`)
    } catch (err: any) {
      setError(err?.message ?? String(err))
    }
  }

  const messages = history.messages ?? []
  const summary = history.summary ?? ''
  const pendingProposals = (history.proposals ?? []).filter((p) => p.status === 'pending')
  const failedProposals = (history.proposals ?? []).filter((p) => p.status === 'failed')
  return (
    <aside className={`chat-drawer ${open ? 'open' : ''}`} aria-hidden={!open}>
      <header className="chat-head">
        <div className="chat-title">Assistant</div>
        <div className="chat-actions">
          <button type="button" className="chat-icon-btn" title="Reset chat" onClick={onReset}>
            Reset
          </button>
          <button type="button" className="chat-icon-btn" title="Close" onClick={onClose}>
            ✕
          </button>
        </div>
      </header>
      <div className="chat-controls">
        <label className="chat-field">
          <span>Provider</span>
          <select value={provider} onChange={(e) => setProvider(e.target.value)}>
            {providers.length === 0 && <option value="">—</option>}
            {providers.map((p) => (
              <option key={p.name} value={p.name}>{p.name}</option>
            ))}
          </select>
        </label>
        <label className="chat-field">
          <span>Model</span>
          <select value={model} onChange={(e) => setModel(e.target.value)}>
            {providers.find((p) => p.name === provider)?.models.map((m) => (
              <option key={m.id} value={m.id}>{m.id}</option>
            ))}
          </select>
        </label>
      </div>
      <div className="chat-body">
        {summary && (
          <div className="chat-summary" title="Earlier turns were compacted into this summary">
            <span className="chat-summary-label">Earlier conversation summary</span>
            <p className="chat-summary-text">{summary}</p>
          </div>
        )}
        {messages.length === 0 && (
          <div className="chat-empty">
            <p>Ask me anything about the app — agents, providers, secrets, runs, or the page you're on.</p>
            <p className="chat-empty-hint">I can read the app and propose changes (you apply them per-proposal). I can never see secret values.</p>
          </div>
        )}
        {messages.map((m, i) => <Message key={i} msg={m} />)}
        {pendingTools.map((t) => (
          <ToolRow key={t.id} tool={t} expanded={expandedTool === t.id} onToggle={() => setExpandedTool(expandedTool === t.id ? null : t.id)} />
        ))}
        {streaming && <div className="chat-typing">…</div>}
        {error && <div className="chat-error">{error}</div>}
        {pendingProposals.length > 0 && (
          <div className="chat-proposals">
            {pendingProposals.map((p) => (
              <ProposalCard key={p.id} proposal={p} onApprove={(action) => onApprove(p, action)} />
            ))}
          </div>
        )}
        {failedProposals.length > 0 && (
          <div className="chat-proposals">
            {failedProposals.map((p) => (
              <ProposalCard key={p.id} proposal={p} onApprove={(action) => onApprove(p, action)} />
            ))}
          </div>
        )}
      </div>
      <footer className="chat-composer">
        <textarea
          className="chat-input"
          placeholder="Ask about agents, config, runs…"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault()
              send()
            }
          }}
          rows={2}
        />
        <button type="button" className="chat-send" onClick={send} disabled={streaming || !draft.trim() || !provider || !model}>
          Send
        </button>
      </footer>
    </aside>
  )
}

function Message({ msg }: { msg: ChatMessage }) {
  const isAssistant = msg.role === 'assistant'
  return (
    <div className={`chat-msg ${msg.role}`}>
      {msg.tool_results && msg.tool_results.length > 0 && (
        <div className="chat-tool-list">
          {msg.tool_results.map((tr) => (
            <ToolRow key={tr.call_id} tool={{ id: tr.call_id, name: '', description: tr.description, result: tr.result }} expanded={false} onToggle={() => {}} />
          ))}
        </div>
      )}
      {isAssistant ? (
        <div
          className="chat-md"
          dangerouslySetInnerHTML={{ __html: renderMarkdown(msg.content) }}
        />
      ) : (
        <div className="chat-msg-body">{msg.content}</div>
      )}
    </div>
  )
}

function ToolRow({ tool, expanded, onToggle }: { tool: { id: string; name: string; description: string; result?: any }; expanded: boolean; onToggle: () => void }) {
  return (
    <div className="chat-tool-row">
      <button type="button" className="chat-tool-oneliner" onClick={onToggle} title="Show details">
        <span className="chat-tool-dot" />
        <span>{tool.description || tool.name || 'tool'}</span>
      </button>
      {expanded && (
        <div className="chat-tool-detail">
          {tool.name && <div className="chat-tool-detail-name">{tool.name}</div>}
          <div className="chat-tool-detail-descr">{tool.description}</div>
          {tool.result !== undefined && (
            <pre className="chat-tool-detail-json">{JSON.stringify(tool.result, null, 2)}</pre>
          )}
        </div>
      )}
    </div>
  )
}

function ProposalCard({ proposal, onApprove }: { proposal: Proposal; onApprove: (action: 'apply' | 'reject') => void }) {
  const [expanded, setExpanded] = useState(false)
  const isPending = proposal.status === 'pending'
  return (
    <div className={`chat-proposal ${proposal.status}`}>
      <div className="chat-proposal-head">
        <span className="chat-proposal-badge">{proposal.kind.replace(/_/g, ' ')}</span>
        <span className="chat-proposal-target">{proposal.target}</span>
      </div>
      <button type="button" className="chat-proposal-desc" onClick={() => setExpanded((e) => !e)}>
        {proposal.description}
      </button>
      {expanded && (
        <pre className="chat-proposal-body">{proposal.body ? JSON.stringify(proposal.body, null, 2) : ''}</pre>
      )}
      {proposal.error && <div className="chat-proposal-error">{proposal.error}</div>}
      <div className="chat-proposal-actions">
        {isPending ? (
          <>
            <button type="button" className="chat-proposal-apply" onClick={() => onApprove('apply')}>Apply</button>
            <button type="button" className="chat-proposal-reject" onClick={() => onApprove('reject')}>Reject</button>
          </>
        ) : (
          <span className="chat-proposal-status">{proposal.status}</span>
        )}
      </div>
    </div>
  )
}
