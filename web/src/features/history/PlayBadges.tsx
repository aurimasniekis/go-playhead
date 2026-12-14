import { Badge } from '@/components/ui/badge'
import type { Play, PlaySource } from '@/lib/api/types'

const SOURCE_LABEL: Record<PlaySource, string> = { live: 'Live', recent: 'Recovered from Spotify', import: 'Imported' }

/** PlayBadges: quiet markers for what is unusual about a play. */
export function PlayBadges({ p }: { p: Play }) {
  if (p.counted && !p.skipped && !p.uncertain && !p.open && p.source === 'live') return null
  return (
    <>
      {!p.counted && (
        <Badge tone="urgent" title="Listened to for less than the minimum share of the track (stats.min_listened_percent), so it is left out of the statistics.">
          Short listen
        </Badge>
      )}
      {p.open && <Badge tone="accent">Playing now</Badge>}
      {p.skipped && <Badge>Skipped</Badge>}
      {p.uncertain && (
        <Badge title="The time listened could not be measured exactly, so it is an estimate.">Estimated</Badge>
      )}
      {p.source !== 'live' && <Badge>{SOURCE_LABEL[p.source]}</Badge>}
    </>
  )
}

