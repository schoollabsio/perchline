// The one error banner every screen shows its failures with, so the face — the red
// border, the red text, and the alert role screen readers announce — is declared once
// instead of once per screen.
interface ErrorBannerProps {
  /** The failure to show. A null message renders nothing, so callers need no guard. */
  message: string | null
}

/**
 * ErrorBanner — the failure a screen's loader or a write raised, on one line.
 *
 * Screens hand it the message they last saw, whether it came from a failed load or
 * from a request the user asked for, and render nothing at all when they have none.
 */
export function ErrorBanner({ message }: ErrorBannerProps) {
  if (!message) return null
  return (
    <div
      className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
      role="alert"
    >
      {message}
    </div>
  )
}