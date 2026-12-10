import { createFileRoute } from '@tanstack/react-router'
import { PlaylistPage } from '@/features/playlists/PlaylistPage'

export const Route = createFileRoute('/_app/playlists/$id')({ component: Playlist })

function Playlist() {
  const { id } = Route.useParams()
  return <PlaylistPage id={id} />
}
