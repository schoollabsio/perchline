// Error-message extraction, shared by every screen that shows a failure.

/** Turn a thrown value into a one-line message for the UI. */
export function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}