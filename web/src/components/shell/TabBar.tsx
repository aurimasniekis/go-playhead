import { Link, useRouterState } from '@tanstack/react-router'
import type { LucideIcon } from 'lucide-react'
import { BarChart3, Disc3, Ellipsis, History, Search } from 'lucide-react'
import { cn } from '@/lib/utils'

interface Tab {
  id: string
  to: string
  label: string
  icon: LucideIcon
  match: (path: string) => boolean
}

const MORE_PATHS = ['/more', '/settings', '/mcp', '/playlists', '/liked']

const tabs: Tab[] = [
  { id: 'now-playing', to: '/', label: 'Now playing', icon: Disc3, match: (p) => p === '/' },
  { id: 'history', to: '/history', label: 'History', icon: History, match: (p) => p === '/history' },
  { id: 'stats', to: '/stats', label: 'Statistics', icon: BarChart3, match: (p) => p === '/stats' },
  { id: 'search', to: '/search', label: 'Search', icon: Search, match: (p) => p === '/search' },
  { id: 'more', to: '/more', label: 'More', icon: Ellipsis, match: (p) => MORE_PATHS.some((m) => p === m || p.startsWith(m + '/')) },
]

/** TabBar: the phone navigation (Now playing · History · Statistics · Search · More), above the home indicator. */
export function TabBar() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return (
    <nav aria-label="Primary" className="fixed inset-x-0 bottom-0 z-40 border-t border-subtle bg-sidebar/85 pb-[env(safe-area-inset-bottom)] backdrop-blur-xl backdrop-saturate-150">
      <ul className="mx-auto flex h-[var(--tabbar-height)] max-w-lg items-stretch">
        {tabs.map((t) => {
          const active = t.match(path)
          return (
            <li key={t.id} className="flex-1">
              <Link
                to={t.to}
                aria-current={active ? 'page' : undefined}
                className={cn(
                  'relative flex h-full flex-col items-center justify-center gap-1 text-[10.5px] leading-3 font-medium transition-colors duration-150 ease-playhead',
                  active ? 'text-accent-fg' : 'text-muted active:text-secondary',
                )}
              >
                {active && <span aria-hidden="true" className="absolute top-0 h-0.5 w-7 rounded-b-full bg-accent" />}
                <span className="order-last">{t.label}</span>
                <t.icon className="size-[18px]" strokeWidth={active ? 2 : 1.75} aria-hidden="true" />
              </Link>
            </li>
          )
        })}
      </ul>
    </nav>
  )
}
