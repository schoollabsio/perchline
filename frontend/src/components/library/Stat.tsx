interface StatProps {
  label: string
  value: string
  accent?: boolean
  mono?: boolean
}

/**
 * The stat row's box model, owned here as utilities; the stylesheet keeps only
 * the presentation (colors, fonts, the divider between rows).
 */
export function Stat({ label, value, accent, mono = true }: StatProps) {
  const cls = ['lib-stat-value', accent ? 'lib-stat-value--accent' : ''].filter(Boolean).join(' ')
  return (
    <div className="lib-stat flex flex-col gap-[3px] px-[18px] py-3">
      <div className="lib-stat-label">{label}</div>
      <div className={mono ? cls : 'lib-stat-value'} style={mono ? undefined : { fontFamily: 'var(--font-sans)', fontWeight: 600, fontSize: 12.5 }}>
        {value}
      </div>
    </div>
  )
}