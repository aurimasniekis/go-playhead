import { createFileRoute } from '@tanstack/react-router'
import { SpotifyPage } from '@/features/spotify/SpotifyPage'

interface SpotifySearch {
  connected?: boolean
  error?: string
}

/** The OAuth callback returns here with `?connected=1` or `?error=<code>`. */
export const Route = createFileRoute('/_app/settings/spotify')({
  validateSearch: (s: Record<string, unknown>): SpotifySearch => ({
    // The router parses "1" to the number 1.
    connected: s.connected === 1 || s.connected === '1' || s.connected === true ? true : undefined,
    error: typeof s.error === 'string' && s.error ? s.error : undefined,
  }),
  component: Spotify,
})

function Spotify() {
  const search = Route.useSearch()
  return <SpotifyPage callback={search} />
}
