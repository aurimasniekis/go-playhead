import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/feedback'

interface Pages {
  hasNextPage: boolean
  isFetchingNextPage: boolean
  isFetchNextPageError: boolean
  fetchNextPage: () => unknown
}

/**
 * LoadMore is the "Load more" button of a list read by hand (no filter set). When the next page fails it says so next
 * to the button, which then retries. `what` names the entries ("tracks", "playlists").
 */
export function LoadMore({ q, filtering, what }: { q: Pages; filtering: boolean; what: string }) {
  if (!q.hasNextPage || filtering) return null
  return (
    <div className="flex flex-col items-center gap-2">
      {q.isFetchNextPageError && !q.isFetchingNextPage && (
        <p role="alert" className="text-center text-[13px] text-urgent-fg">
          Could not load more {what}.
        </p>
      )}
      <Button onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
        {q.isFetchingNextPage && <Spinner label={`Loading more ${what}`} />}
        {q.isFetchingNextPage ? 'Loading' : q.isFetchNextPageError ? 'Try again' : 'Load more'}
      </Button>
    </div>
  )
}
