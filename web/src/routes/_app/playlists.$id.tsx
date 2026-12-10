import { createFileRoute } from '@tanstack/react-router'
import { parseLibrarySearch } from '@/lib/library-filter'
import { PlaylistPage } from '@/features/playlists/PlaylistPage'

export const Route = createFileRoute('/_app/playlists/$id')({ component: Playlist, validateSearch: parseLibrarySearch })

function Playlist() {
  const { id } = Route.useParams()
  return <PlaylistPage id={id} />
}
