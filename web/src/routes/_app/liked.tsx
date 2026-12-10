import { createFileRoute } from '@tanstack/react-router'
import { parseLibrarySearch } from '@/lib/library-filter'
import { LikedSongsPage } from '@/features/playlists/LikedSongsPage'

export const Route = createFileRoute('/_app/liked')({ component: LikedSongsPage, validateSearch: parseLibrarySearch })
