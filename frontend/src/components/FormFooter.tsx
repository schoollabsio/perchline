interface FormFooterProps {
  /** True while the request is in flight — disables both buttons. */
  saving: boolean
  /** True in create mode, where the primary button offers the create label. */
  isCreate: boolean
  /** Omit to hide the Cancel button. */
  onCancel?: () => void
  onSubmit: () => void
  /** Primary-button label in create mode, e.g. "Add secret". */
  createLabel: string
  /** Primary-button label in edit mode, e.g. "Save". */
  editLabel: string
}

/**
 * The Cancel/Save button pair every entity form ends with, so the label
 * expression — "Saving…" while in flight, then the create or edit label —
 * exists once.
 */
export function FormFooter({ saving, isCreate, onCancel, onSubmit, createLabel, editLabel }: FormFooterProps) {
  return (
    <div className="agent-form-footer">
      {onCancel && (
        <button type="button" className="btn-ghost" onClick={onCancel} disabled={saving}>
          Cancel
        </button>
      )}
      <button type="button" className="btn-primary" onClick={onSubmit} disabled={saving}>
        {saving ? 'Saving…' : isCreate ? createLabel : editLabel}
      </button>
    </div>
  )
}