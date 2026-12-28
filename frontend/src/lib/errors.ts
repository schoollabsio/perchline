// Error-message extraction, shared by every screen that shows a failure.
//
// A rejected promise is not guaranteed to carry an Error (it can carry a
// string), so anything that is not an Error falls back to its string form.

/** The message a thrown value carries, or the thrown value's string form. */
export function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
