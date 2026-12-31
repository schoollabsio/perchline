import { Lines } from './Lines'

/** Route adapter kept for callers that use the detail page directly. */
export function LineDetail({ lineId }: { lineId: string }) {
  return <Lines lineId={lineId} />
}
