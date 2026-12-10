import * as React from 'react'
import { Link } from '@tanstack/react-router'
import type { LucideIcon } from 'lucide-react'
import { PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { Logo } from '@/components/brand/Logo'
import { IconButton } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/tooltip'
import { useConnection } from '@/lib/connection'
import { useSession } from '@/lib/session'
import { toggleSidebar } from '@/lib/ui-store'
import { cn } from '@/lib/utils'
import { mainNav, systemNav, visible } from './nav'
import { ConnectionDot, UserMenu } from './UserMenu'

/**
 * Sidebar (desktop, DESIGN.md "Layout"): logo, the main pages, System, then
 * connection status and the user menu. `collapsed` renders the 60 px icon rail.
 */
export function Sidebar({ collapsed, canToggle }: { collapsed: boolean; canToggle: boolean }) {
  const { data: session } = useSession()
  const conn = useConnection()
  const main = visible(mainNav.items, session)
  const system = visible(systemNav.items, session)

  return (
    <aside
      aria-label="Sidebar"
      className={cn(
        'sticky top-0 flex h-dvh shrink-0 flex-col border-r border-subtle bg-sidebar transition-[width] duration-200 ease-playhead',
        collapsed ? 'w-[var(--rail-width)]' : 'w-[var(--sidebar-width)]',
      )}
    >
      <div className={cn('flex h-14 shrink-0 items-center', collapsed ? 'justify-center' : 'justify-between pr-2.5 pl-5')}>
        <Link to="/" aria-label="PlayHead, go to Now playing" className="rounded-md">
          {collapsed ? <Logo variant="mark" size={24} title="" /> : <Logo variant="full" size={22} title="" />}
        </Link>
        {canToggle && !collapsed && <IconButton label="Collapse sidebar" shortcut="[" icon={<PanelLeftClose />} size="icon-sm" onClick={toggleSidebar} tooltipSide="right" />}
      </div>

      <nav aria-label="Primary" className={cn('no-scrollbar min-h-0 flex-1 overflow-y-auto pb-4', collapsed ? 'px-2.5' : 'px-3')}>
        <NavGroup label={mainNav.label} collapsed={collapsed} first>
          {main.map((n) => (
            <NavLink key={n.id} to={n.to} label={n.label} icon={n.icon} collapsed={collapsed} shortcut={n.shortcut} />
          ))}
        </NavGroup>

        <NavGroup label="System" collapsed={collapsed}>
          {system.map((n) => (
            <NavLink key={n.id} to={n.to} label={n.label} icon={n.icon} collapsed={collapsed} shortcut={n.shortcut} />
          ))}
        </NavGroup>
      </nav>

      <div className={cn('shrink-0 border-t border-subtle', collapsed ? 'flex flex-col items-center gap-1.5 px-2.5 py-3' : 'px-3 pt-2.5 pb-3')}>
        {collapsed ? (
          <>
            {canToggle && <IconButton label="Expand sidebar" shortcut="[" icon={<PanelLeftOpen />} onClick={toggleSidebar} tooltipSide="right" />}
            <Tooltip content={conn.label} side="right">
              <span role="status" aria-label={conn.label} className="flex size-10 items-center justify-center">
                <ConnectionDot state={conn.state} />
              </span>
            </Tooltip>
            <UserMenu compact side="right" />
          </>
        ) : (
          <>
            <div role="status" className="mb-1.5 flex h-7 items-center gap-2 px-2 text-meta font-normal text-muted">
              <ConnectionDot state={conn.state} />
              {conn.label}
            </div>
            <UserMenu />
          </>
        )}
      </div>
    </aside>
  )
}

function NavGroup({ label, collapsed, first, children }: { label: string; collapsed: boolean; first?: boolean; children: React.ReactNode }) {
  const id = React.useId()
  return (
    <div className={cn(first ? 'mt-2' : collapsed ? 'mt-3 border-t border-subtle pt-3' : 'mt-6')}>
      {!collapsed && (
        <p id={id} className="mb-1 px-2.5 text-micro text-muted">
          {label}
        </p>
      )}
      <ul className="flex flex-col gap-px" aria-labelledby={collapsed ? undefined : id} aria-label={collapsed ? label : undefined}>
        {children}
      </ul>
    </div>
  )
}

const itemClass = (collapsed: boolean) =>
  cn(
    'group relative flex items-center rounded-md text-[14px] font-medium text-secondary transition-colors duration-150 ease-playhead',
    'hover:bg-surface-hover hover:text-primary',
    'data-[status=active]:bg-surface-hover data-[status=active]:text-primary',
    collapsed ? 'size-10 justify-center' : 'h-8 gap-2.5 px-2.5',
  )

interface NavLinkProps {
  to: string
  label: string
  icon: LucideIcon
  collapsed: boolean
  shortcut?: string
}

function NavLink({ to, label, icon: Icon, collapsed, shortcut }: NavLinkProps) {
  const link = (
    // eslint-disable-next-line @typescript-eslint/no-explicit-any -- nav targets are data-driven paths
    <Link to={to as any} activeOptions={{ exact: to === '/' }} className={itemClass(collapsed)} aria-label={collapsed ? label : undefined}>
      <Icon className="size-4 shrink-0 text-muted transition-colors group-hover:text-secondary group-data-[status=active]:text-accent-fg" strokeWidth={1.75} aria-hidden="true" />
      {!collapsed && <span className="min-w-0 flex-1 truncate">{label}</span>}
    </Link>
  )
  return (
    <li>
      {collapsed ? (
        <Tooltip content={label} shortcut={shortcut} side="right">
          {link}
        </Tooltip>
      ) : (
        link
      )}
    </li>
  )
}
