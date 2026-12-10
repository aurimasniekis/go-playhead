import { createFileRoute } from '@tanstack/react-router'
import { parseLibrarySearch } from '@/lib/library-filter'
import { PlaylistsPage } from '@/features/playlists/PlaylistsPage'

export const Route = createFileRoute('/_app/playlists/')({ component: PlaylistsPage, validateSearch: parseLibrarySearch })
