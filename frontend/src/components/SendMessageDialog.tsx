import { useEffect, useRef, useState } from 'react'
import { api, type OperatorView } from '../lib/api'
import { trapTabKey } from '../lib/focus'
import { errMessage } from '../lib/errors'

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
  const dialogRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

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
        if (alive) setError(errMessage(e))
      })
    return () => {
      alive = false
    }
  }, [open])

  // Contain focus in the modal, support Escape, and restore the trigger on close.
  useEffect(() => {
    if (!open) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const dialog = dialogRef.current
    if (dialog) {
      if (inputRef.current) inputRef.current.focus({ preventScroll: true })
      else dialog.focus({ preventScroll: true })
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        onCloseRef.current()
        return
      }
      if (dialog) trapTabKey(dialog, event)
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true })
    }
  }, [open])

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
      setError(errMessage(e))
      setSending(false)
    }
  }

  const operator = operators?.find((a) => a.id === operatorId)

  return (
    <div
      className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-[rgba(18,24,29,0.66)] p-5 backdrop-blur-[3px]"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Send a message"
        tabIndex={-1}
        className="my-auto flex w-full max-w-[460px] flex-col gap-2.5 rounded-[10px] border border-line bg-panel px-5 pt-5 pb-4 shadow-[0_24px_60px_rgba(0,0,0,0.45)]"
      >
        <div className="mb-0.5 flex items-start justify-between gap-3">
          <div className="flex flex-col gap-1">
            <div className="font-mono text-[9.5px] font-bold uppercase tracking-[0.2em] text-accent">Send a message</div>
            <div className="mt-0.5 font-display text-[19px] font-medium tracking-[0.01em] text-bright">Invoke an operator</div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="h-[30px] w-[30px] shrink-0 cursor-pointer rounded-md border border-line-2 bg-transparent text-[17px] leading-none text-dim transition-colors hover:bg-panel-2 hover:text-bright"
          >
            ×
          </button>
        </div>

        <label htmlFor="dialog-agent" className="font-mono text-[9.5px] font-bold uppercase tracking-[0.14em] text-dim">
          Operator
        </label>
        {operators === null ? (
          <div className="flex h-[38px] items-center rounded-md border border-line bg-bg-2 px-2.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim">
            loading operators…
          </div>
        ) : (
          <select
            id="dialog-agent"
            value={operatorId}
            onChange={(e) => setOperatorId(e.target.value)}
            className="h-[38px] w-full rounded-md border border-line bg-bg-2 px-2.5 text-xs text-bright outline-none transition-[border-color,box-shadow] focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]"
          >
            {operators.map((a) => (
              <option key={a.id} value={a.id} disabled={a.enabled === false}>
                {a.name}
                {a.enabled === false ? ' — disabled' : ''}
              </option>
            ))}
          </select>
        )}

        <label htmlFor="dialog-input" className="font-mono text-[9.5px] font-bold uppercase tracking-[0.14em] text-dim">
          Message
        </label>
        <textarea
          id="dialog-input"
          ref={inputRef}
          rows={4}
          placeholder="Message for the operator — it becomes the run's input."
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') send()
          }}
          className="min-h-[92px] max-h-[240px] w-full resize-y rounded-md border border-line bg-bg-2 px-3 py-2.5 text-[13px] leading-relaxed text-bright outline-none transition-[border-color,box-shadow] focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)] placeholder:text-dim"
        />

        {error ? <div className="font-mono text-[10.5px] tracking-[0.03em] text-err">{error}</div> : null}

        <div className="flex items-center justify-end gap-2.5 pt-1">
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