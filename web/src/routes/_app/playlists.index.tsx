import { createFileRoute } from '@tanstack/react-router'
import { PlaylistsPage } from '@/features/playlists/PlaylistsPage'

export const Route = createFileRoute('/_app/playlists/')({ component: PlaylistsPage })
