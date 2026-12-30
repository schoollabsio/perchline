import { renderMarkdown } from '../lib/markdown'
import { useEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { focusFirst } from '../lib/focus'
import { usePathname } from '../lib/router'
import { loadChat, resetChat, sendChat, approveProposal, type ChatHistory, type ChatMessage, type ChatToolResult, type ChatEvent, type Proposal } from '../lib/chat'

/** Floating right-side chat drawer. Rendered in App.tsx. */
export function ChatDrawer({
  open,
  onClose,
  escapeEnabled = true,
}: {
  open: boolean
  onClose: () => void
  escapeEnabled?: boolean
}) {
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
  const drawerRef = useRef<HTMLElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

  // Keep the closed drawer out of the keyboard tab order, move focus into it
  // when opened, and return focus to the trigger when it is dismissed.
  useEffect(() => {
    if (!open) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const drawer = drawerRef.current
    if (drawer) focusFirst(drawer)

    return () => {
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true })
    }
  }, [open])

  // App disables this handler while the send dialog is topmost, so one Escape
  // keypress cannot dismiss both open overlays.
  useEffect(() => {
    if (!open || !escapeEnabled) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      onCloseRef.current()
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open, escapeEnabled])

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
    <aside
      ref={drawerRef}
      aria-hidden={!open}
      inert={!open}
      tabIndex={-1}
      aria-label="AI assistant"
      className={`fixed top-0 right-0 z-40 flex h-full w-full flex-col border-l border-line bg-[#14181d] transition-transform duration-200 ease-out sm:w-[420px] ${
        open ? 'translate-x-0' : 'translate-x-full'
      }`}
    >
      <header className="flex shrink-0 items-center justify-between border-b border-line px-4 py-3.5">
        <div className="font-display text-[15px] font-bold text-bright">Assistant</div>
        <div className="flex gap-2">
          <button
            type="button"
            title="Reset chat"
            onClick={onReset}
            className="h-[30px] cursor-pointer rounded-lg border border-line bg-transparent px-2.5 text-xs text-dim transition-colors hover:border-accent hover:text-bright"
          >
            Reset
          </button>
          <button
            type="button"
            title="Close"
            onClick={onClose}
            className="h-[30px] cursor-pointer rounded-lg border border-line bg-transparent px-2.5 text-xs text-dim transition-colors hover:border-accent hover:text-bright"
          >
            ✕
          </button>
        </div>
      </header>
      <div className="grid shrink-0 grid-cols-2 gap-2 border-b border-line px-3.5 py-2.5">
        <label className="flex min-w-0 flex-col gap-1">
          <span className="text-[10px] uppercase tracking-[0.08em] text-dim">Provider</span>
          <select
            value={provider}
            onChange={(e) => setProvider(e.target.value)}
            className="h-8 w-full min-w-0 rounded-lg border border-line bg-bg-2 px-2 text-xs text-bright"
          >
            {providers.length === 0 && <option value="">—</option>}
            {providers.map((p) => (
              <option key={p.name} value={p.name}>{p.name}</option>
            ))}
          </select>
        </label>
        <label className="flex min-w-0 flex-col gap-1">
          <span className="text-[10px] uppercase tracking-[0.08em] text-dim">Model</span>
          <select
            value={model}
            onChange={(e) => setModel(e.target.value)}
            className="h-8 w-full min-w-0 rounded-lg border border-line bg-bg-2 px-2 text-xs text-bright"
          >
            {providers.find((p) => p.name === provider)?.models.map((m) => (
              <option key={m.id} value={m.id}>{m.id}</option>
            ))}
          </select>
        </label>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-y-auto p-3.5">
        {summary && (
          <div className="my-1 rounded-[10px] border border-[rgba(13,117,98,0.35)] bg-[rgba(13,117,98,0.10)] px-3 py-2.5" title="Earlier turns were compacted into this summary">
            <span className="text-[9px] uppercase tracking-[0.08em] text-accent">Earlier conversation summary</span>
            <p className="mt-1 whitespace-pre-wrap text-xs leading-normal text-dim">{summary}</p>
          </div>
        )}
        {messages.length === 0 && (
          <div className="px-1 py-4 text-xs leading-normal text-dim">
            <p className="mb-2">Ask me anything about the app — operators, providers, secrets, runs, or the page you're on.</p>
            <p className="text-[11px] opacity-80">I can read the app and propose changes (you apply them per-proposal). I can never see secret values.</p>
          </div>
        )}
        {messages.map((m, i) => <Message key={i} msg={m} />)}
        {pendingTools.map((t) => (
          <ToolRow key={t.id} tool={t} expanded={expandedTool === t.id} onToggle={() => setExpandedTool(expandedTool === t.id ? null : t.id)} />
        ))}
        {streaming && <div className="self-start px-1.5 py-0.5 text-lg tracking-[0.2em] text-dim">…</div>}
        {error && <div className="self-stretch rounded-[10px] border border-[rgba(255,120,120,0.4)] bg-[rgba(255,120,120,0.08)] px-2.5 py-2 text-xs text-[#ffb3b3]">{error}</div>}
        {pendingProposals.length > 0 && (
          <div className="my-2 flex flex-col gap-2">
            {pendingProposals.map((p) => (
              <ProposalCard key={p.id} proposal={p} onApprove={(action) => onApprove(p, action)} />
            ))}
          </div>
        )}
        {failedProposals.length > 0 && (
          <div className="my-2 flex flex-col gap-2">
            {failedProposals.map((p) => (
              <ProposalCard key={p.id} proposal={p} onApprove={(action) => onApprove(p, action)} />
            ))}
          </div>
        )}
      </div>
      <footer className="flex shrink-0 items-end gap-2 border-t border-line p-3">
        <textarea
          placeholder="Ask about operators, config, runs…"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault()
              send()
            }
          }}
          rows={2}
          className="min-h-[44px] max-h-[140px] flex-1 resize-y rounded-[10px] border border-line bg-bg-2 px-3 py-2.5 text-[13px] leading-normal text-bright placeholder:text-dim"
        />
        <button
          type="button"
          onClick={send}
          disabled={streaming || !draft.trim() || !provider || !model}
          className="h-10 cursor-pointer rounded-[10px] bg-accent px-4 text-xs font-bold text-[#17332E] disabled:cursor-not-allowed disabled:opacity-45"
        >
          Send
        </button>
      </footer>
    </aside>
  )
}

function Message({ msg }: { msg: ChatMessage }) {
  const isAssistant = msg.role === 'assistant'
  return (
    <div className={`flex self-stretch flex-col gap-1.5 ${isAssistant ? 'items-stretch' : 'items-end'}`}>
      {msg.tool_results && msg.tool_results.length > 0 && (
        <div className="flex w-full flex-col gap-1.5">
          {msg.tool_results.map((tr) => (
            <ToolRow key={tr.call_id} tool={{ id: tr.call_id, name: '', description: tr.description, result: tr.result }} expanded={false} onToggle={() => {}} />
          ))}
        </div>
      )}
      {isAssistant ? (
        <div className="chat-md" dangerouslySetInnerHTML={{ __html: renderMarkdown(msg.content) }} />
      ) : (
        <div className="max-w-[88%] whitespace-pre-wrap break-words rounded-xl rounded-br-sm bg-accent px-3 py-2.5 text-[13px] leading-relaxed text-[#17332E]">
          {msg.content}
        </div>
      )}
    </div>
  )
}

function ToolRow({ tool, expanded, onToggle }: { tool: { id: string; name: string; description: string; result?: any }; expanded: boolean; onToggle: () => void }) {
  return (
    <div className="w-full">
      <button
        type="button"
        onClick={onToggle}
        title="Show details"
        className="flex w-full cursor-pointer items-center gap-2 rounded-lg border border-line bg-bg-2 px-2.5 py-1.5 text-left text-[11px] text-dim transition-colors hover:border-accent hover:text-bright"
      >
        <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent" />
        <span>{tool.description || tool.name || 'tool'}</span>
      </button>
      {expanded && (
        <div className="mt-1.5 rounded-[10px] border border-line p-3">
          {tool.name && <div className="mb-1 text-[10px] uppercase tracking-[0.08em] text-accent">{tool.name}</div>}
          <div className="mb-2 text-xs text-bright">{tool.description}</div>
          {tool.result !== undefined && (
            <pre className="m-0 max-h-[260px] overflow-y-auto whitespace-pre-wrap break-words font-mono text-[10px] text-dim">
              {JSON.stringify(tool.result, null, 2)}
            </pre>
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
    <div className={`flex flex-col gap-2 rounded-[10px] border border-l-[3px] bg-bg-2 px-3 py-2.5 ${proposal.status === 'failed' ? 'border-l-[#C4473D]' : 'border-l-accent'}`}>
      <div className="flex items-center justify-between gap-2">
        <span className="rounded-md bg-[rgba(13,117,98,0.12)] px-[7px] py-0.5 font-mono text-[10px] uppercase tracking-[0.06em] text-accent">
          {proposal.kind.replace(/_/g, ' ')}
        </span>
        <span className="font-mono text-[11px] text-dim">{proposal.target}</span>
      </div>
      <button type="button" onClick={() => setExpanded((e) => !e)} className="cursor-pointer border-0 bg-none p-0 text-left font-sans text-[13px] text-bright">
        {proposal.description}
      </button>
      {expanded && (
        <pre className="m-0 max-h-[160px] overflow-y-auto whitespace-pre-wrap break-words rounded-lg border border-line bg-[#14181d] px-2.5 py-2 font-mono text-[11px] text-dim">
          {proposal.body ? JSON.stringify(proposal.body, null, 2) : ''}
        </pre>
      )}
      {proposal.error && <div className="text-[11px] text-[#C4473D]">{proposal.error}</div>}
      <div className="flex gap-2">
        {isPending ? (
          <>
            <button
              type="button"
              onClick={() => onApprove('apply')}
              className="cursor-pointer rounded-lg bg-accent px-3.5 py-1.5 text-xs font-semibold text-[#17332E]"
            >
              Apply
            </button>
            <button
              type="button"
              onClick={() => onApprove('reject')}
              className="cursor-pointer rounded-lg border border-line bg-transparent px-3.5 py-1.5 text-xs text-dim"
            >
              Reject
            </button>
          </>
        ) : (
          <span className="font-mono text-[11px] uppercase tracking-[0.06em] text-dim">{proposal.status}</span>
        )}
      </div>
    </div>
  )
}