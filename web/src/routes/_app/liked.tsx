import { createFileRoute } from '@tanstack/react-router'
import { LikedSongsPage } from '@/features/playlists/LikedSongsPage'

export const Route = createFileRoute('/_app/liked')({ component: LikedSongsPage })
