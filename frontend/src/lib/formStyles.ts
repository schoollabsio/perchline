/* ---- form styling ----
 * The form is styled entirely with utilities: field labels are small uppercase
 * mono eyebrows over the control, every two-field row collapses to one column
 * below md, the model editor stacks to a single column below md, and the help
 * lines wrap — so each field fits the viewport at phone widths without a
 * stylesheet media query. */

/** The field label: the small uppercase caption above a control. */
export const labelCls = 'flex flex-col gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** The control itself: dark input face, accent focus ring. Callers append the
 *  font family (`font-sans` or `font-mono`) so exactly one face is emitted. */
export const controlBase =
  'w-full box-border rounded-md border border-line bg-bg-2 px-[11px] py-[9px] text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'

/** Data fields (ids, durations, env vars, URLs, model ids) render in the mono face. */
export const monoInput = `${controlBase} font-mono`

/** A two-field row: one column below md, two from md up. */
export const rowCls = 'grid grid-cols-1 gap-3 md:grid-cols-2'

/** The small uppercase section captions (Status, Schedule, Auth). */
export const captionCls = 'font-mono text-[9px] uppercase tracking-[0.12em] text-dim'

/** The small help lines under the fields. */
export const helpCls = 'font-sans text-[11.5px] leading-[1.55] tracking-[0.02em] text-dim'