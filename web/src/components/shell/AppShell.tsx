import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { installKeyboardVars } from '@/lib/keyboard'
import { useLayoutMode } from '@/lib/platform'
import { installShortcuts, openShortcutsHelp, useShortcut } from '@/lib/shortcuts'
import { toggleSidebar, useUI } from '@/lib/ui-store'
import { cn } from '@/lib/utils'
import { mainNav, systemNav } from './nav'
import { ShortcutsHelp } from './ShortcutsHelp'
import { Sidebar } from './Sidebar'
import { TabBar } from './TabBar'

/**
 * AppShell: sidebar (desktop ≥ 1024 px, icon rail from 768 px) or tab bar
 * (phones and the installed PWA), plus the overlays every screen shares:
 * shortcuts help.
 */
export function AppShell({ children }: { children: React.ReactNode }) {
  const mode = useLayoutMode()
  const collapsedPref = useUI((s) => s.sidebarCollapsed)
  const mobile = mode === 'mobile'
  React.useEffect(installShortcuts, [])
  React.useEffect(installKeyboardVars, [])
  useGlobalShortcuts(mode === 'desktop')

  return (
    <div className="flex min-h-dvh" data-shell={mode}>
      <a href="#main" className="sr-only-focusable fixed top-2 left-2 z-[90] rounded-md bg-accent-solid px-3 py-1.5 text-[13px] font-medium text-on-accent">
        Skip to content
      </a>
      {!mobile && <Sidebar collapsed={mode === 'rail' || collapsedPref} canToggle={mode === 'desktop'} />}
      <main
        id="main"
        tabIndex={-1}
        className={cn('min-w-0 flex-1 outline-none', mobile && 'pt-[env(safe-area-inset-top)]')}
        style={mobile ? { paddingBottom: 'calc(var(--tabbar-height) + env(safe-area-inset-bottom) + 16px)' } : { paddingBottom: 48 }}
      >
        {children}
      </main>
      {mobile && <TabBar />}
      <ShortcutsHelp />
    </div>
  )
}

/** Navigation chords come from the nav definition, so the sidebar tooltips and the help list always agree. */
const NAV_SHORTCUTS = [...mainNav.items, ...systemNav.items].filter((n) => n.shortcut)

function useGlobalShortcuts(desktop: boolean) {
  const navigate = useNavigate()
  useShortcut('?', openShortcutsHelp, { description: 'Keyboard shortcuts', scope: 'General' })
  useShortcut('[', toggleSidebar, { description: 'Toggle sidebar', scope: 'General' }, desktop)
  for (const n of NAV_SHORTCUTS) {
    // NAV_SHORTCUTS is a constant list, so the hook order is stable.
    // eslint-disable-next-line react-hooks/rules-of-hooks
    useShortcut(n.shortcut!, () => navigate({ to: n.to as never }), { description: `Go to ${n.label}`, scope: 'Navigation' })
  }
}
