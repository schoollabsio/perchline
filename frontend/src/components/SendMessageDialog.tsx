import { useEffect, useRef, useState } from 'react'
import { api, ApiError, type OperatorView } from '../lib/api'

interface Props {
  open: boolean
  onClose(): void
  onSent(runId: string): void
}

/**
 * "Send a message" dialog — enqueues an operator run from the UI via the existing
 * invoke endpoint (POST /v2/operators/{id}/invoke). The run is recorded with
 * trigger "http" (see docs/api.md).
 */
export function SendMessageDialog({ open, onClose, onSent }: Props) {
  const [operators, setOperators] = useState<OperatorView[] | null>(null)
  const [operatorId, setOperatorId] = useState('')
  const [input, setInput] = useState('')
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)

  // Load operators on open (and reset the form each time).
  useEffect(() => {
    if (!open) return
    let alive = true
    setInput('')
    setError(null)
    setSending(false)
    setOperatorId('')
    setOperators(null)
    api
      .operators()
      .then((list) => {
        if (!alive) return
        setOperators(list)
        const first = list.find((a) => a.enabled !== false) ?? list[0]
        setOperatorId(first?.id ?? '')
      })
      .catch((e) => {
        if (alive) setError(e instanceof ApiError ? e.message : e instanceof Error ? e.message : String(e))
      })
    return () => {
      alive = false
    }
  }, [open])

  // Escape closes.
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  // Autofocus the message box.
  useEffect(() => {
    if (open) inputRef.current?.focus()
  }, [open, operators])

  if (!open) return null

  const send = async () => {
    const operator = operators?.find((a) => a.id === operatorId)
    if (!operator || !input.trim() || sending) return
    setSending(true)
    setError(null)
    try {
      const res = await api.invoke(operatorId, input.trim())
      onSent(res.run_id)
    } catch (e) {
      setError(e instanceof ApiError ? e.message : e instanceof Error ? e.message : String(e))
      setSending(false)
    }
  }

  const operator = operators?.find((a) => a.id === operatorId)

  return (
    <div className="dialog-overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dialog-panel" role="dialog" aria-modal="true" aria-label="Send a message">
        <div className="dialog-head">
          <div className="dialog-headtext">
            <div className="dialog-kicker">Send a message</div>
            <div className="dialog-title">Invoke an operator</div>
          </div>
          <button type="button" className="dialog-close" onClick={onClose} aria-label="Close dialog">
            ×
          </button>
        </div>

        <label className="dialog-label" htmlFor="dialog-agent">Operator</label>
        {operators === null ? (
          <div className="dialog-loading">loading operators…</div>
        ) : (
          <select
            id="dialog-agent"
            className="dialog-agent"
            value={operatorId}
            onChange={(e) => setOperatorId(e.target.value)}
          >
            {operators.map((a) => (
              <option key={a.id} value={a.id} disabled={a.enabled === false}>
                {a.name}
                {a.enabled === false ? ' — disabled' : ''}
              </option>
            ))}
          </select>
        )}

        <label className="dialog-label" htmlFor="dialog-input">Message</label>
        <textarea
          id="dialog-input"
          ref={inputRef}
          className="dialog-input"
          rows={4}
          placeholder="Message for the operator — it becomes the run's input."
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') send()
          }}
        />

        {error ? <div className="dialog-error">{error}</div> : null}

        <div className="dialog-footer">
          <button type="button" className="btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button
            type="button"
            className="btn-primary"
            onClick={send}
            disabled={!operatorId || !input.trim() || sending}
          >
            {sending ? 'Sending…' : 'Send'}
          </button>
        </div>
      </div>
    </div>
  )
}
