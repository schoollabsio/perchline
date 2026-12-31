import { useState } from 'react'
import { api, type LineView, type OperatorView } from '../lib/api'
import { useFormSubmit } from '../lib/useFormSubmit'
import { FormFooter } from './FormFooter'

interface FormState {
  id: string
  name: string
  description: string
  output: string
  leadOperatorId: string
  parentLineId: string
}

function defaultForm(): FormState {
  return { id: '', name: '', description: '', output: '', leadOperatorId: '', parentLineId: '' }
}

function formFrom(line: LineView): FormState {
  return {
    id: line.id,
    name: line.name ?? '',
    description: line.description ?? '',
    output: line.output ?? '',
    leadOperatorId: line.lead_operator_id ?? '',
    parentLineId: line.parent_line_id ?? '',
  }
}

const labelCls = 'flex flex-col gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'
const controlBase =
  'w-full box-border rounded-md border border-line bg-bg-2 px-[11px] py-[9px] text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'
const monoInput = `${controlBase} font-mono`
const rowCls = 'grid grid-cols-1 gap-3 md:grid-cols-2'

/** Edit the organizational metadata of one Line. No runtime behavior is owned here. */
export function LineForm({
  line,
  lines,
  operators,
  onSaved,
  onCancel,
}: {
  line?: LineView
  lines: LineView[]
  operators: OperatorView[]
  onSaved: () => void
  onCancel?: () => void
}) {
  const isCreate = !line
  const [form, setForm] = useState<FormState>(() => (line ? formFrom(line) : defaultForm()))
  const { saving, error, fail, run } = useFormSubmit()
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }))

  const save = async () => {
    const id = form.id.trim()
    if (isCreate && !id) return fail('ID is required')
    if (isCreate && id.includes('/')) return fail('ID must not contain a slash')
    if (isCreate && (id === '.' || id === '..')) return fail('ID must not be "." or ".."')

    const body = {
      name: form.name.trim(),
      description: form.description.trim(),
      output: form.output.trim(),
      lead_operator_id: form.leadOperatorId || null,
      parent_line_id: form.parentLineId || null,
    }
    await run(async () => {
      if (isCreate) {
        await api.createLine({ ...body, id })
      } else {
        await api.updateLine(line!.id, body)
      }
      onSaved()
    })
  }

  const availableLines = lines.filter((candidate) => candidate.id !== line?.id)
  return (
    <div className="flex flex-col gap-[11px]">
      {isCreate && (
        <label className={labelCls}>
          ID
          <input value={form.id} onChange={(e) => set('id', e.target.value)} placeholder="my-line" className={monoInput} />
        </label>
      )}
      <div className={rowCls}>
        <label className={labelCls}>
          Name
          <input value={form.name} onChange={(e) => set('name', e.target.value)} className={`${controlBase} font-sans`} />
        </label>
        <label className={labelCls}>
          Output contract
          <input
            value={form.output}
            onChange={(e) => set('output', e.target.value)}
            placeholder="What this Line produces (optional)"
            className={`${controlBase} font-sans`}
          />
        </label>
      </div>
      <label className={labelCls}>
        Description
        <textarea
          rows={2}
          value={form.description}
          onChange={(e) => set('description', e.target.value)}
          className={`${controlBase} font-sans min-h-[60px] resize-y leading-[1.55]`}
        />
      </label>
      <div className={rowCls}>
        <label className={labelCls}>
          Lead operator
          <select
            value={form.leadOperatorId}
            onChange={(e) => set('leadOperatorId', e.target.value)}
            className={`${controlBase} cursor-pointer font-sans`}
          >
            <option value="">No lead</option>
            {operators.map((operator) => (
              <option key={operator.id} value={operator.id}>{operator.name ? `${operator.name} (${operator.id})` : operator.id}</option>
            ))}
            {form.leadOperatorId && !operators.some((operator) => operator.id === form.leadOperatorId) && (
              <option value={form.leadOperatorId}>{form.leadOperatorId} (unknown)</option>
            )}
          </select>
        </label>
        <label className={labelCls}>
          Parent Line
          <select
            value={form.parentLineId}
            onChange={(e) => set('parentLineId', e.target.value)}
            className={`${controlBase} cursor-pointer font-sans`}
          >
            <option value="">No parent</option>
            {availableLines.map((candidate) => (
              <option key={candidate.id} value={candidate.id}>{candidate.name ? `${candidate.name} (${candidate.id})` : candidate.id}</option>
            ))}
            {form.parentLineId && !availableLines.some((candidate) => candidate.id === form.parentLineId) && (
              <option value={form.parentLineId}>{form.parentLineId} (unknown)</option>
            )}
          </select>
        </label>
      </div>
      <p className="m-0 font-sans text-[11.5px] leading-[1.55] text-dim">
        Lines are organizational only. Output and Lead are optional; an empty Line is valid. Deleting a Line detaches its operators and promotes its direct children.
      </p>
      {error && <div className="font-mono text-[10.5px] tracking-[0.03em] text-err">{error}</div>}
      <FormFooter
        saving={saving}
        isCreate={isCreate}
        onCancel={onCancel}
        onSubmit={save}
        createLabel="Create line"
        editLabel="Save"
      />
    </div>
  )
}
