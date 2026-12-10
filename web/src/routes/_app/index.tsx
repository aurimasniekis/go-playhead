import { createFileRoute } from '@tanstack/react-router'
import { NowPlayingPage } from '@/features/playback/NowPlayingPage'

export const Route = createFileRoute('/_app/')({ component: NowPlayingPage })
